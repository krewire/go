package kiw

import (
	"strings"
	"testing"
)

func TestDesugarCallExpressions(t *testing.T) {
	cases := []struct {
		name string
		in   string
		want string
	}{
		{
			name: "html attr interpolation",
			in:   `<a href={url('docs', '/getting-started')}>Docs</a>`,
			want: `<a href={{url "docs" "/getting-started"}}>Docs</a>`,
		},
		{
			name: "component prop call",
			in:   `<Button Variant="primary" Href={url('docs', '/start')} />`,
			want: `{{component "Button" (dict "Variant" "primary" "Href" (url "docs" "/start"))}}`,
		},
		{
			name: "nested call and ident",
			in:   `<img src={storage(user.avatar)} alt={user.name} />`,
			want: `<img src={{storage .User.Avatar}} alt={{.User.Name}} />`,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := DesugarTemplate(tc.in)
			if err != nil {
				t.Fatalf("DesugarTemplate(%q) error = %v", tc.in, err)
			}
			if strings.TrimSpace(got) != tc.want {
				t.Errorf("got %q, want %q", strings.TrimSpace(got), tc.want)
			}
		})
	}
}

func TestDesugarTagControlFlow(t *testing.T) {
	in := `<if={user.loggedIn}>
  <span>{user.name}</span>
<else if={user.pending}>
  <span>Pending</span>
<else>
  <a href={url('auth', '/login')}>Sign in</a>
</if>
<if={role('superadmin', 'admin')}>
  <a>Open Admin Panel</a>
</if>
<for item, i in={courses}>
  <li>{i}: {item.title}</li>
</for>`

	got, err := DesugarTemplate(in)
	if err != nil {
		t.Fatalf("DesugarTemplate error = %v", err)
	}

	wants := []string{
		"{{if .User.LoggedIn}}",
		"{{.User.Name}}",
		"{{else if .User.Pending}}",
		"{{else}}",
		`{{url "auth" "/login"}}`,
		`{{if role . "superadmin" "admin"}}`,
		"{{range $i, $item := .Courses}}",
		"{{$i}}: {{$item.Title}}",
		"{{end}}",
	}
	for _, w := range wants {
		if !strings.Contains(got, w) {
			t.Errorf("output missing %q:\n%s", w, got)
		}
	}
}

func TestDesugarNestedTernary(t *testing.T) {
	in := `<aside role="{role ? role : variant == 'error' ? 'alert' : 'note'}"></aside>`
	got, err := DesugarTemplate(in)
	if err != nil {
		t.Fatalf("DesugarTemplate error = %v", err)
	}
	want := `<aside role="{{if .Role}}{{.Role}}{{else}}{{if eq .Variant "error"}}alert{{else}}note{{end}}{{end}}"></aside>`
	if strings.TrimSpace(got) != want {
		t.Errorf("got %q, want %q", strings.TrimSpace(got), want)
	}
}

func TestDesugarGoTemplatePrefixExpr(t *testing.T) {
	in := `<if={index $.Content.Stale $c.Slug}><for item in={index $.Content.Stale $c.Slug}><li>{item}</li></for></if>`
	got, err := DesugarTemplate(in)
	if err != nil {
		t.Fatalf("DesugarTemplate error = %v", err)
	}
	want := `{{if index $.Content.Stale $c.Slug}}{{range $item := index $.Content.Stale $c.Slug}}<li>{{$item}}</li>{{end}}{{end}}`
	if strings.TrimSpace(got) != want {
		t.Errorf("got %q, want %q", strings.TrimSpace(got), want)
	}
}

func TestDesugarLoopScopeForClassComponentsAndPunnedProps(t *testing.T) {
	in := `<for plan, i in={plans}>
  <Card {plan} title="{plan.name}" variant={plan.variant} label={header} client:visible>
    <p class:featured={plan.featured}>{plan.price}</p>
    <div slot="card-header"><span>{i}</span></div>
  </Card>
</for>`
	got, err := DesugarTemplate(in)
	if err != nil {
		t.Fatalf("DesugarTemplate error = %v", err)
	}
	wants := []string{
		`{{range $i, $plan := .Plans}}`,
		`"plan" $plan`,
		`"title" $plan.Name`,
		`"variant" $plan.Variant`,
		`"label" $.Header`,
		`class=\"{{if $plan.Featured}}featured{{end}}\"`,
		`"CardHeader" "<span>{{$i}}</span>"`,
		`{{$plan.Price}}`,
	}
	for _, w := range wants {
		if !strings.Contains(got, w) {
			t.Errorf("output missing %q:\n%s", w, got)
		}
	}

	wrapped, err := DesugarTemplate("<Container>\n" + in + "\n</Container>")
	if err != nil {
		t.Fatalf("DesugarTemplate wrapped error = %v", err)
	}
	if !strings.Contains(wrapped, `{{component "Container"`) || !strings.Contains(wrapped, `range $i, $plan := .Plans`) || !strings.Contains(wrapped, `$plan.Featured`) {
		t.Errorf("wrapped output lost loop scope:\n%s", wrapped)
	}
}

func TestDesugarMixedNestedLoops(t *testing.T) {
	in := `<for g in={groups}>{#each g.items as item}{g.title}:{item.name}{/each}</for>`
	got, err := DesugarTemplate(in)
	if err != nil {
		t.Fatalf("DesugarTemplate error = %v", err)
	}
	want := `{{range $g := .Groups}}{{range $item := $g.Items}}{{$g.Title}}:{{$item.Name}}{{end}}{{end}}`
	if got != want {
		t.Errorf("got %q, want %q", got, want)
	}
}

func TestDesugarHTMLCommentsPreserved(t *testing.T) {
	in := "<div>\n<!-- <if={ignored}> {secret} <Button /> -->\n<Card><!-- say \"hi\" --></Card>\n</div>"
	got, err := DesugarTemplate(in)
	if err != nil {
		t.Fatalf("DesugarTemplate error = %v", err)
	}
	if !strings.Contains(got, `<!-- <if={ignored}> {secret} <Button /> -->`) {
		t.Errorf("comment should remain untouched, got:\n%s", got)
	}
	if !strings.Contains(got, `"Body" "<!-- say \"hi\" -->"`) {
		t.Errorf("comment inside component body should be properly escaped, got:\n%s", got)
	}
	aligned := AlignedBody(in)
	if strings.Count(aligned, "\n") != strings.Count(in, "\n") {
		t.Errorf("AlignedBody line count mismatch: got %d want %d", strings.Count(aligned, "\n"), strings.Count(in, "\n"))
	}
}

func TestDesugarStrictEqualityAndEscapedQuotes(t *testing.T) {
	cases := []struct {
		in   string
		want string
	}{
		{
			`<if={status === 'ok' && msg !== "a\"b"}><span>yes</span></if>`,
			`{{if and (eq .Status "ok") (ne .Msg "a\"b")}}<span>yes</span>{{end}}`,
		},
		{
			`<a data-mode?={active ? 'on' : 'off'}>go</a>`,
			`<a{{if .Active}} data-mode="on"{{else}} data-mode="off"{{end}}>go</a>`,
		},
		{
			`<Card><div slot="card-header">Title</div></Card>`,
			`{{component "Card" (dict "CardHeader" "Title")}}`,
		},
	}
	for _, tc := range cases {
		got, err := DesugarTemplate(tc.in)
		if err != nil {
			t.Fatalf("DesugarTemplate(%q) error = %v", tc.in, err)
		}
		if got != tc.want {
			t.Errorf("input %q\n got %q\nwant %q", tc.in, got, tc.want)
		}
	}
}
