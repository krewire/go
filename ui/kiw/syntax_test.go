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
