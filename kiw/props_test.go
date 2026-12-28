package kiw

import (
	"reflect"
	"testing"
)

func TestPropAliases(t *testing.T) {
	cases := map[string][]string{
		"variant":       {"variant", "Variant"},
		"Variant":       {"Variant", "variant"},
		"aria-label":    {"aria-label", "AriaLabel", "ariaLabel"},
		"show_value":    {"show_value", "ShowValue", "showValue"},
		"property-name": {"property-name", "PropertyName", "propertyName"},
		"brand-name":    {"brand-name", "BrandName", "brandName"},
		"id":            {"id", "Id", "ID"},
		"":              nil,
	}
	for in, want := range cases {
		if got := PropAliases(in); !reflect.DeepEqual(got, want) {
			t.Errorf("PropAliases(%q) = %v, want %v", in, got, want)
		}
	}

	// Verify kebab-case with initialisms / github
	ghAliases := PropAliases("github-url")
	mustContain := []string{"github-url", "GithubUrl", "githubUrl", "gitHubURL", "githubURL", "GitHubURL"}
	for _, expected := range mustContain {
		found := false
		for _, a := range ghAliases {
			if a == expected {
				found = true
				break
			}
		}
		if !found {
			t.Errorf("PropAliases(\"github-url\") missing alias %q, got: %v", expected, ghAliases)
		}
	}
}

func TestDesugarComponent_HTMLEntitiesAndASCIICodes(t *testing.T) {
	_, call := desugarComponent("Card", `title="ui &amp; tui" subtitle="&#65;&#66; &#x26; &copy; &rarr; &lt;tag&gt;"`, "", "")
	if got, want := call.Props["title"], "ui & tui"; got != want {
		t.Errorf("title prop = %q, want %q", got, want)
	}
	if got, want := call.Props["subtitle"], "AB & © → <tag>"; got != want {
		t.Errorf("subtitle prop = %q, want %q", got, want)
	}
}

func TestDesugarComponent_MultiMustacheAttribute(t *testing.T) {
	out, call := desugarComponent("Button", `Href="{{$.Prefix}}/paths/{{$pc.Path.Slug}}" ariaLabel="{{$.T.ViewPath}} {{$pc.Path.Title}}"`, "", "")
	if got, want := call.Props["Href"], "{{$.Prefix}}/paths/{{$pc.Path.Slug}}"; got != want {
		t.Errorf("Href prop = %q, want %q", got, want)
	}
	wantOut := `{{component "Button" (dict "Href" "{{$.Prefix}}/paths/{{$pc.Path.Slug}}" "ariaLabel" "{{$.T.ViewPath}} {{$pc.Path.Title}}" "__ctx" $)}}`
	if out != wantOut {
		t.Errorf("desugared = %s, want %s", out, wantOut)
	}
}

func TestDesugarOptionalAttr_NestedTernaryElseIf(t *testing.T) {
	mod, err := ParseKiw(`<a rel?={rel ? rel : target ? 'noopener' : ''} tabindex?={disabled ? '-1' : tabIndex ? tabIndex : ''}>x</a>`)
	if err != nil {
		t.Fatalf("ParseKiw: %v", err)
	}
	want := `<a{{if .Rel}} rel="{{.Rel}}"{{else if .Target}} rel="noopener"{{end}}{{if .Disabled}} tabindex="-1"{{else if .TabIndex}} tabindex="{{.TabIndex}}"{{end}}>x</a>`
	if mod.Body != want {
		t.Errorf("got  %s\nwant %s", mod.Body, want)
	}
}

func TestDesugarClassCall_NamedDefaults(t *testing.T) {
	mod, err := ParseKiw(`<a class="{class("btn", variant: "primary", size: "md", class)}">x</a>`)
	if err != nil {
		t.Fatalf("ParseKiw: %v", err)
	}
	want := `<a class="{{class "btn" .Variant "primary" .Size "md" .Class}}">x</a>`
	if mod.Body != want {
		t.Errorf("got  %s\nwant %s", mod.Body, want)
	}
}

func TestDesugarExpressions_CompleteOperators(t *testing.T) {
	cases := []struct {
		in   string
		want string
	}{
		{`<span>{title ?? "Untitled"}</span>`, `<span>{{or .Title "Untitled"}}</span>`},
		{`<span>{title || "Fallback"}</span>`, `<span>{{or .Title "Fallback"}}</span>`},
		{`<a href="{course.Lessons[0].Slug}">go</a>`, `<a href="{{(index .Course.Lessons 0).Slug}}">go</a>`},
		{`<span>{meta["lang"]}</span>`, `<span>{{index .Meta "lang"}}</span>`},
		{`<if={user != nil && count > -1}>ok</if>`, `{{if and (ne .User nil) (gt .Count -1)}}ok{{end}}`},
		{`<div data="{ tab: 0 }" :class="{ 'is-active': tab === 0 }">x</div>`, `<div data="{ tab: 0 }" :class="{ 'is-active': tab === 0 }">x</div>`},
		{`<Badge label="{user.Name ?? 'Guest'}" />`, `{{component "Badge" (dict "label" (or .User.Name "Guest"))}}`},
		{`<Button Href="{$.Prefix}/paths/{pc.Path.Slug}" />`, `{{component "Button" (dict "Href" "{{$.Prefix}}/paths/{{.Pc.Path.Slug}}" "__ctx" .)}}`},
		{`<td>{job.LastRunAt.Format('2006-01-02 15:04:05')}</td>`, `<td>{{.Job.LastRunAt.Format "2006-01-02 15:04:05"}}</td>`},
	}
	for _, tc := range cases {
		mod, err := ParseKiw(tc.in)
		if err != nil {
			t.Fatalf("ParseKiw(%q): %v", tc.in, err)
		}
		if mod.Body != tc.want {
			t.Errorf("ParseKiw(%q)\n got: %s\nwant: %s", tc.in, mod.Body, tc.want)
		}
	}
}
