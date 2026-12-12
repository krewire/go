package mutate

import (
	"go/ast"
	"go/constant"
	"go/token"
	"go/types"
	"path/filepath"
	"sort"
	"time"
)

// Operator is a mutation operator family.
type Operator string

const (
	// Arithmetic swaps + -, * /, maps % to *, and swaps the matching
	// assignment operators and ++/--.
	Arithmetic Operator = "arithmetic"
	// Relational replaces a comparison with every other comparison valid for
	// its operand type and with the constants true and false (full ROR set).
	Relational Operator = "relational"
	// Boolean swaps && ||, removes !, and swaps the literals true and false.
	Boolean Operator = "boolean"
)

// AllOperators is the default operator set.
var AllOperators = []Operator{Arithmetic, Relational, Boolean}

// Status is the evaluation outcome of a mutant.
type Status string

const (
	StatusPending   Status = ""
	StatusKilled    Status = "killed"
	StatusSurvived  Status = "survived"
	StatusTimeout   Status = "timeout"   // counted as killed
	StatusStillborn Status = "stillborn" // does not compile; excluded from the score
	StatusPruned    Status = "pruned"    // not evaluated; see Mutant.Pruned
	StatusSkipped   Status = "skipped"   // outside the requested scope
)

// Mutant is one syntactic change: bytes [Offset, End) of File are replaced
// by Replacement.
type Mutant struct {
	ID          int           `json:"id"`
	File        string        `json:"file"` // base name inside the package
	Line        int           `json:"line"`
	Col         int           `json:"col"`
	Offset      int           `json:"offset"`
	End         int           `json:"end"`
	Operator    Operator      `json:"operator"`
	Original    string        `json:"original"`
	Replacement string        `json:"replacement"`
	Site        int           `json:"site"` // mutants of one expression share a site
	Pruned      string        `json:"pruned,omitempty"`
	Status      Status        `json:"status,omitempty"`
	Duration    time.Duration `json:"durationNs,omitempty"`
	path        string        // absolute path of File
	ordered     bool          // relational site with ordered operands
	dead        bool          // inside a branch the compiler eliminates
	identity    bool          // arithmetic swap that is an algebraic identity
	siteOp      string        // comparison operator of a relational site
}

var arithSwap = map[token.Token]token.Token{
	token.ADD: token.SUB, token.SUB: token.ADD,
	token.MUL: token.QUO, token.QUO: token.MUL, token.REM: token.MUL,
	token.ADD_ASSIGN: token.SUB_ASSIGN, token.SUB_ASSIGN: token.ADD_ASSIGN,
	token.MUL_ASSIGN: token.QUO_ASSIGN, token.QUO_ASSIGN: token.MUL_ASSIGN,
	token.INC: token.DEC, token.DEC: token.INC,
}

var relOps = []token.Token{token.LSS, token.LEQ, token.GTR, token.GEQ, token.EQL, token.NEQ}

// Generate returns the mutants of p for the given operators (all when none
// are given), ordered by file and offset, with IDs assigned in that order.
// Constant declarations and constant expressions are not mutated.
func Generate(p *Package, ops ...Operator) []Mutant {
	if len(ops) == 0 {
		ops = AllOperators
	}
	enabled := map[Operator]bool{}
	for _, o := range ops {
		enabled[o] = true
	}
	g := &generator{p: p, on: enabled}
	for _, f := range p.Files {
		g.file = f
		g.walk(f.AST, false)
	}
	sort.SliceStable(g.out, func(i, j int) bool {
		a, b := g.out[i], g.out[j]
		if a.File != b.File {
			return a.File < b.File
		}
		return a.Offset < b.Offset
	})
	for i := range g.out {
		g.out[i].ID = i + 1
	}
	return g.out
}

type generator struct {
	p    *Package
	on   map[Operator]bool
	file *File
	site int
	out  []Mutant
}

// walk visits n; dead marks subtrees the compiler removes (constant-false
// branches).
func (g *generator) walk(n ast.Node, dead bool) {
	ast.Inspect(n, func(n ast.Node) bool {
		switch x := n.(type) {
		case *ast.GenDecl:
			return x.Tok != token.CONST
		case *ast.IfStmt:
			if c, ok := g.constBool(x.Cond); ok {
				if x.Init != nil {
					g.walk(x.Init, dead)
				}
				g.walk(x.Body, dead || !c)
				if x.Else != nil {
					g.walk(x.Else, dead || c)
				}
				return false
			}
		case *ast.BinaryExpr:
			if g.isConst(x) {
				return false
			}
			g.binary(x, dead)
		case *ast.UnaryExpr:
			if x.Op == token.NOT && g.on[Boolean] && !g.isConst(x) {
				g.site++
				g.add(x.OpPos, x.OpPos+1, Boolean, "!", "", dead, false, false)
			}
		case *ast.Ident:
			if g.on[Boolean] && (x.Name == "true" || x.Name == "false") && g.isUniverse(x) {
				g.site++
				repl := "false"
				if x.Name == "false" {
					repl = "true"
				}
				g.add(x.Pos(), x.End(), Boolean, x.Name, repl, dead, false, false)
			}
		case *ast.AssignStmt:
			if to, ok := arithSwap[x.Tok]; ok && g.on[Arithmetic] && len(x.Lhs) == 1 && g.numeric(x.Lhs[0]) {
				g.site++
				g.add(x.TokPos, x.TokPos+token.Pos(len(x.Tok.String())), Arithmetic, x.Tok.String(), to.String(), dead, g.identity(x.Tok, x.Rhs[0]), false)
			}
		case *ast.IncDecStmt:
			if g.on[Arithmetic] {
				g.site++
				g.add(x.TokPos, x.TokPos+2, Arithmetic, x.Tok.String(), arithSwap[x.Tok].String(), dead, false, false)
			}
		}
		return true
	})
}

func (g *generator) binary(x *ast.BinaryExpr, dead bool) {
	opEnd := x.OpPos + token.Pos(len(x.Op.String()))
	switch x.Op {
	case token.ADD, token.SUB, token.MUL, token.QUO, token.REM:
		if !g.on[Arithmetic] || !g.numeric(x) {
			return
		}
		g.site++
		g.add(x.OpPos, opEnd, Arithmetic, x.Op.String(), arithSwap[x.Op].String(), dead, g.identity(x.Op, x.Y), false)
	case token.LAND, token.LOR:
		if !g.on[Boolean] {
			return
		}
		to := token.LOR
		if x.Op == token.LOR {
			to = token.LAND
		}
		g.site++
		g.add(x.OpPos, opEnd, Boolean, x.Op.String(), to.String(), dead, false, false)
	case token.LSS, token.LEQ, token.GTR, token.GEQ, token.EQL, token.NEQ:
		if !g.on[Relational] {
			return
		}
		ordered := g.ordered(x.X) || g.ordered(x.Y)
		g.site++
		first := len(g.out)
		defer func() {
			for i := first; i < len(g.out); i++ {
				g.out[i].siteOp = x.Op.String()
			}
		}()
		for _, to := range relOps {
			if to == x.Op || (!ordered && to != token.EQL && to != token.NEQ) {
				continue
			}
			g.add(x.OpPos, opEnd, Relational, x.Op.String(), to.String(), dead, false, ordered)
		}
		src := string(g.file.Src[g.off(x.Pos()):g.off(x.End())])
		g.add(x.Pos(), x.End(), Relational, src, "true", dead, false, ordered)
		g.add(x.Pos(), x.End(), Relational, src, "false", dead, false, ordered)
	}
}

func (g *generator) add(pos, end token.Pos, op Operator, orig, repl string, dead, identity, ordered bool) {
	p := g.p.Fset.Position(pos)
	g.out = append(g.out, Mutant{
		File: filepath.Base(g.file.Path), Line: p.Line, Col: p.Column,
		Offset: g.off(pos), End: g.off(end), Operator: op, Original: orig, Replacement: repl,
		Site: g.site, path: g.file.Path, ordered: ordered, dead: dead, identity: identity,
	})
}

func (g *generator) off(p token.Pos) int { return g.p.Fset.Position(p).Offset }

func (g *generator) tv(e ast.Expr) (types.TypeAndValue, bool) {
	tv, ok := g.p.Info.Types[e]
	return tv, ok
}

func (g *generator) isConst(e ast.Expr) bool {
	tv, ok := g.tv(e)
	return ok && tv.Value != nil
}

func (g *generator) constBool(e ast.Expr) (bool, bool) {
	tv, ok := g.tv(e)
	if !ok || tv.Value == nil || tv.Value.Kind() != constant.Bool {
		return false, false
	}
	return constant.BoolVal(tv.Value), true
}

func (g *generator) basic(e ast.Expr) (*types.Basic, bool) {
	tv, ok := g.tv(e)
	if !ok || tv.Type == nil {
		return nil, false
	}
	b, ok := tv.Type.Underlying().(*types.Basic)
	return b, ok
}

// numeric reports whether e is an integer, float or complex value.
func (g *generator) numeric(e ast.Expr) bool {
	b, ok := g.basic(e)
	return ok && b.Info()&types.IsNumeric != 0
}

func (g *generator) ordered(e ast.Expr) bool {
	b, ok := g.basic(e)
	return ok && b.Info()&types.IsOrdered != 0
}

func (g *generator) isUniverse(id *ast.Ident) bool {
	obj, ok := g.p.Info.Uses[id]
	return ok && obj == types.Universe.Lookup(id.Name)
}

// identity reports whether swapping op is an algebraic identity because the
// right operand is the constant 0 (+, -) or 1 (*, /).
func (g *generator) identity(op token.Token, y ast.Expr) bool {
	tv, ok := g.tv(y)
	if !ok || tv.Value == nil {
		return false
	}
	switch op {
	case token.ADD, token.SUB, token.ADD_ASSIGN, token.SUB_ASSIGN:
		return constant.Sign(tv.Value) == 0
	case token.MUL, token.QUO, token.MUL_ASSIGN, token.QUO_ASSIGN:
		return constant.Compare(tv.Value, token.EQL, constant.MakeInt64(1))
	}
	return false
}
