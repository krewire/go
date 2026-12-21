package ts

import "embed"

//go:embed embedded/reactive/core.ts
var reactiveCoreTS string

//go:embed embedded/reactive/directives
var directiveFS embed.FS

func mustReadDirective(name string) string {
	b, err := directiveFS.ReadFile("embedded/reactive/directives/" + name + ".ts")
	if err != nil {
		panic("ts: missing embedded directive " + name + ": " + err.Error())
	}
	return string(b)
}

type directiveSpec struct {
	name     string
	triggers []string
	body     string
}

var directiveRegistry = []directiveSpec{
	{name: "show", triggers: []string{"show", "data"}, body: mustReadDirective("show")},
	{name: "text", triggers: []string{"text", "data"}, body: mustReadDirective("text")},
	{name: "html", triggers: []string{"html"}, body: mustReadDirective("html")},
	{name: "effect", triggers: []string{"effect"}, body: mustReadDirective("effect")},
	{name: "bind", triggers: []string{"bind", ":"}, body: mustReadDirective("bind")},
	{name: "on", triggers: []string{"on", "@"}, body: mustReadDirective("on")},
	{name: "model", triggers: []string{"model"}, body: mustReadDirective("model")},
	{name: "if", triggers: []string{"if"}, body: mustReadDirective("if")},
	{name: "for", triggers: []string{"for"}, body: mustReadDirective("for")},
}
