package orm_test

import (
	"context"
	"path/filepath"
	"testing"

	"pkg.krewire.com/go/data/orm"
	"pkg.krewire.com/go/data/orm/schema"
	_ "pkg.krewire.com/go/data/sqlite"
)

type morphPost struct {
	ID       int64           `orm:"primary_key;auto_increment"`
	Title    string          `orm:"column:title"`
	Cover    *morphImage     `orm:"morph_one:imageable;morph_value:posts"`
	Comments []*morphComment `orm:"morph_many:commentable;morph_value:posts"`
	Tags     []*morphTag     `orm:"morph_to_many:taggable;join_table:taggables;morph_value:posts"`
}

func (morphPost) TableName() string { return "posts" }

type morphVideo struct {
	ID       int64           `orm:"primary_key;auto_increment"`
	Title    string          `orm:"column:title"`
	Comments []*morphComment `orm:"morph_many:commentable;morph_value:videos"`
}

func (morphVideo) TableName() string { return "videos" }

type morphImage struct {
	ID            int64  `orm:"primary_key;auto_increment"`
	URL           string `orm:"column:url"`
	ImageableType string `orm:"column:imageable_type"`
	ImageableID   int64  `orm:"column:imageable_id"`
}

func (morphImage) TableName() string { return "images" }

type morphComment struct {
	ID              int64  `orm:"primary_key;auto_increment"`
	Body            string `orm:"column:body"`
	CommentableType string `orm:"column:commentable_type"`
	CommentableID   int64  `orm:"column:commentable_id"`
	Commentable     any    `orm:"morph_to:commentable"`
}

func (morphComment) TableName() string { return "comments" }

type morphTag struct {
	ID   int64  `orm:"primary_key;auto_increment"`
	Name string `orm:"column:name"`
}

func (morphTag) TableName() string { return "tags" }

type nestedParent struct {
	ID       int64          `orm:"primary_key;auto_increment"`
	Name     string         `orm:"column:name"`
	Children []*nestedChild `orm:"has_many;foreign_key:parent_id"`
}

func (nestedParent) TableName() string { return "nested_parents" }

type nestedChild struct {
	ID       int64             `orm:"primary_key;auto_increment"`
	ParentID int64             `orm:"column:parent_id"`
	Title    string            `orm:"column:title"`
	Items    []*nestedGrandkid `orm:"has_many;foreign_key:child_id"`
}

func (nestedChild) TableName() string { return "nested_children" }

type nestedGrandkid struct {
	ID      int64  `orm:"primary_key;auto_increment"`
	ChildID int64  `orm:"column:child_id"`
	Label   string `orm:"column:label"`
}

func (nestedGrandkid) TableName() string { return "nested_grandkids" }

func TestPolymorphicRelationsAndNestedPreload(t *testing.T) {
	ctx := context.Background()
	db, err := orm.OpenForEnv(ctx, "local", filepath.Join(t.TempDir(), "poly.db"), "")
	if err != nil {
		t.Fatalf("OpenForEnv local: %v", err)
	}
	defer db.Close()

	sb := schema.NewBuilder(ctx, db)
	for name, fn := range map[string]func(*schema.Blueprint){
		"posts": func(tb *schema.Blueprint) {
			tb.ID()
			tb.String("title", 200)
		},
		"videos": func(tb *schema.Blueprint) {
			tb.ID()
			tb.String("title", 200)
		},
		"images": func(tb *schema.Blueprint) {
			tb.ID()
			tb.String("url", 255)
			tb.String("imageable_type", 64)
			tb.BigInteger("imageable_id")
		},
		"comments": func(tb *schema.Blueprint) {
			tb.ID()
			tb.String("body", 255)
			tb.String("commentable_type", 64)
			tb.BigInteger("commentable_id")
		},
		"tags": func(tb *schema.Blueprint) {
			tb.ID()
			tb.String("name", 100)
		},
		"taggables": func(tb *schema.Blueprint) {
			tb.BigInteger("morph_tag_id")
			tb.String("taggable_type", 64)
			tb.BigInteger("taggable_id")
		},
		"nested_parents": func(tb *schema.Blueprint) {
			tb.ID()
			tb.String("name", 100)
		},
		"nested_children": func(tb *schema.Blueprint) {
			tb.ID()
			tb.BigInteger("parent_id")
			tb.String("title", 100)
		},
		"nested_grandkids": func(tb *schema.Blueprint) {
			tb.ID()
			tb.BigInteger("child_id")
			tb.String("label", 100)
		},
	} {
		if err := sb.Create(name, fn); err != nil {
			t.Fatalf("create table %s: %v", name, err)
		}
	}

	if _, err := db.Exec(ctx, `INSERT INTO posts (id, title) VALUES (1, 'Hello ORM')`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(ctx, `INSERT INTO videos (id, title) VALUES (10, 'ORM Tour')`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(ctx, `INSERT INTO images (id, url, imageable_type, imageable_id) VALUES (1, '/cover.png', 'posts', 1)`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(ctx, `INSERT INTO comments (id, body, commentable_type, commentable_id) VALUES (1, 'Nice post', 'posts', 1), (2, 'Great video', 'videos', 10)`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(ctx, `INSERT INTO tags (id, name) VALUES (5, 'go'), (6, 'orm')`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(ctx, `INSERT INTO taggables (morph_tag_id, taggable_type, taggable_id) VALUES (5, 'posts', 1), (6, 'posts', 1)`); err != nil {
		t.Fatal(err)
	}

	var posts []*morphPost
	if err := db.Model(&morphPost{}).Preload("Cover").Preload("Comments").Preload("Tags").FindAll(&posts); err != nil {
		t.Fatalf("preload post morphs: %v", err)
	}
	if len(posts) != 1 || posts[0].Cover == nil || posts[0].Cover.URL != "/cover.png" {
		t.Fatalf("unexpected Cover preload: %+v", posts)
	}
	if len(posts[0].Comments) != 1 || posts[0].Comments[0].Body != "Nice post" {
		t.Fatalf("unexpected Comments preload: %+v", posts[0].Comments)
	}
	if len(posts[0].Tags) != 2 {
		t.Fatalf("expected 2 morph_to_many tags, got %d", len(posts[0].Tags))
	}

	db.RegisterMorphTargets(map[string]any{
		"posts":  &morphPost{},
		"videos": &morphVideo{},
	})
	var comments []*morphComment
	if err := db.Model(&morphComment{}).Preload("Commentable").FindAll(&comments); err != nil {
		t.Fatalf("preload morph_to: %v", err)
	}
	if len(comments) != 2 {
		t.Fatalf("expected 2 comments, got %d", len(comments))
	}
	if p, ok := comments[0].Commentable.(*morphPost); !ok || p.Title != "Hello ORM" {
		t.Fatalf("expected Commentable[0] to be *morphPost, got %#v", comments[0].Commentable)
	}
	if v, ok := comments[1].Commentable.(*morphVideo); !ok || v.Title != "ORM Tour" {
		t.Fatalf("expected Commentable[1] to be *morphVideo, got %#v", comments[1].Commentable)
	}

	if _, err := db.Exec(ctx, `INSERT INTO nested_parents (id, name) VALUES (1, 'Root')`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(ctx, `INSERT INTO nested_children (id, parent_id, title) VALUES (11, 1, 'Child A')`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(ctx, `INSERT INTO nested_grandkids (id, child_id, label) VALUES (101, 11, 'Leaf 1')`); err != nil {
		t.Fatal(err)
	}

	var roots []*nestedParent
	if err := db.Model(&nestedParent{}).Preload("Children.Items").FindAll(&roots); err != nil {
		t.Fatalf("nested preload: %v", err)
	}
	if len(roots) != 1 || len(roots[0].Children) != 1 || len(roots[0].Children[0].Items) != 1 || roots[0].Children[0].Items[0].Label != "Leaf 1" {
		t.Fatalf("unexpected nested preload tree: %+v", roots)
	}
}
