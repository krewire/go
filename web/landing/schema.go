package landing

import (
	_ "embed"
	"encoding/json"

	"github.com/krewire/krewire/web/pixel"
)

// PageSchema is the published JSON Schema (draft 2020-12) of the page data
// format for the default registry. An agent can generate a page against it,
// then call Validate for structured errors (path, rule, message) to repair
// the page iteratively. It is kept equal to DefaultRegistry().JSONSchema() by
// a test.
//
//go:embed page.schema.json
var PageSchema []byte

// SchemaID is the $id of PageSchema.
const SchemaID = "https://krewire.com/schemas/landing-page.json"

// JSONSchema returns the JSON Schema of pages built from the registry.
func (r *Registry) JSONSchema() []byte {
	defs := map[string]any{
		"visibility": obj(map[string]any{
			"device": map[string]any{"enum": []string{"all", "desktop", "mobile"}, "description": "Rendered as a CSS class; the HTML is the same on every device."},
			"login":  map[string]any{"enum": []string{"any", "member", "guest"}, "description": "Decided on the server; member sections are never sent to anonymous visitors."},
		}, nil),
		"link": obj(map[string]any{
			"kind":   map[string]any{"enum": linkKinds, "description": "home, page, product and category are resolved at render time; url is a manual link."},
			"target": map[string]any{"type": "string", "pattern": targetRe.String(), "description": "Slug or id of the page, product or category."},
			"url":    map[string]any{"type": "string", "maxLength": 2048, "pattern": `^(?!\s*([jJ][aA][vV][aA][sS][cC][rR][iI][pP][tT]|[dD][aA][tT][aA]|[vV][bB][sS][cC][rR][iI][pP][tT]):)`, "description": "Manual URL: relative, http, https, mailto or tel. javascript: and data: are refused."},
		}, []string{"kind"}),
	}
	var variants []any
	for _, typ := range r.order {
		t := r.types[typ]
		name := "section." + typ
		variants = append(variants, map[string]any{"$ref": "#/$defs/" + name})
		props := map[string]any{}
		var required []string
		for _, p := range t.Props {
			props[p.Name] = propSchema(p)
			if p.Required {
				required = append(required, p.Name)
			}
		}
		fields := map[string]any{
			"id":         map[string]any{"type": "string", "pattern": idRe.String(), "description": "Anchor id; unique in the page."},
			"type":       map[string]any{"const": typ},
			"visibility": map[string]any{"$ref": "#/$defs/visibility"},
			"props":      obj(props, required),
		}
		if t.Children != NoChildren {
			item := "#/$defs/section"
			if t.ChildType != "" {
				item = "#/$defs/section." + t.ChildType
			}
			fields["children"] = map[string]any{"type": "array", "maxItems": MaxChildren, "items": map[string]any{"$ref": item}}
		}
		s := obj(fields, []string{"type"})
		s["description"] = t.Description + " Rendered by the krewire/ui component " + t.Component + "."
		defs[name] = s
	}
	defs["section"] = map[string]any{"oneOf": variants}
	doc := map[string]any{
		"$schema":              "https://json-schema.org/draft/2020-12/schema",
		"$id":                  SchemaID,
		"title":                "Krewire landing page",
		"description":          "A landing page stored as a tree of typed sections. Containers nest up to the depth limit; Validate reports problems as {path, rule, message}.",
		"type":                 "object",
		"required":             []string{"schemaVersion", "title", "sections"},
		"additionalProperties": false,
		"properties": map[string]any{
			"schemaVersion": map[string]any{"const": SchemaVersion},
			"slug":          map[string]any{"type": "string", "pattern": slugRe.String()},
			"title":         map[string]any{"type": "string", "minLength": 1},
			"description":   map[string]any{"type": "string"},
			"lang":          map[string]any{"type": "string"},
			"theme": obj(map[string]any{
				"width": map[string]any{"enum": widthValues[1:], "description": "Overrides the store default page width."},
				"font":  map[string]any{"enum": fontValues[1:], "description": "Overrides the store default font."},
			}, nil),
			"seo": obj(map[string]any{
				"title":       map[string]any{"type": "string", "maxLength": maxSEOTitle, "description": "Overrides <title> and og:title."},
				"description": map[string]any{"type": "string", "maxLength": maxSEODescription, "description": "Overrides the meta and og:description."},
				"canonical":   map[string]any{"type": "string", "format": "uri-reference", "maxLength": 2048, "description": "Canonical URL: relative, http or https."},
				"ogImage":     map[string]any{"type": "string", "format": "uri-reference", "maxLength": 2048, "description": "og:image URL: relative, http or https."},
				"noindex":     map[string]any{"type": "boolean", "description": "Emit <meta name=\"robots\" content=\"noindex\">."},
			}, nil),
			"pixels": obj(map[string]any{
				"meta":      map[string]any{"type": "string", "pattern": pixel.Specs[pixel.Meta].IDPattern.String(), "description": "Meta Pixel ID; empty inherits the store default."},
				"tiktok":    map[string]any{"type": "string", "pattern": pixel.Specs[pixel.TikTok].IDPattern.String(), "description": "TikTok Pixel ID; empty inherits the store default."},
				"googleAds": map[string]any{"type": "string", "pattern": pixel.Specs[pixel.GoogleAds].IDPattern.String(), "description": "Google Ads AW-ID or AW-ID/LABEL; empty inherits the store default."},
			}, nil),
			"global":   map[string]any{"type": "string", "pattern": targetRe.String(), "description": "Id of the store's global settings record; empty uses the store default."},
			"sections": map[string]any{"type": "array", "maxItems": MaxSections, "items": map[string]any{"$ref": "#/$defs/section"}},
		},
		"$defs": defs,
	}
	b, err := json.MarshalIndent(doc, "", "  ")
	if err != nil {
		panic(err)
	}
	return append(b, '\n')
}

func obj(props map[string]any, required []string) map[string]any {
	o := map[string]any{"type": "object", "additionalProperties": false, "properties": props}
	if len(required) > 0 {
		o["required"] = required
	}
	return o
}

func propSchema(p Prop) map[string]any {
	max := p.Max
	if max == 0 {
		max = defaultMax[p.Kind]
	}
	var s map[string]any
	switch p.Kind {
	case KindBool:
		s = map[string]any{"type": "boolean"}
	case KindEnum:
		s = map[string]any{"type": "string", "enum": p.Enum}
	case KindLink:
		s = map[string]any{"$ref": "#/$defs/link"}
	case KindURL:
		s = map[string]any{"type": "string", "format": "uri-reference", "maxLength": max, "pattern": `^(?!\s*[a-zA-Z][a-zA-Z0-9+.-]*:)|^\s*[hH][tT][tT][pP][sS]?:`}
	case KindList:
		props := map[string]any{}
		var required []string
		for _, f := range p.Item {
			props[f.Name] = propSchema(f)
			if f.Required {
				required = append(required, f.Name)
			}
		}
		s = map[string]any{"type": "array", "maxItems": max, "items": obj(props, required)}
	default:
		s = map[string]any{"type": "string", "maxLength": max}
		if spec, ok := pixel.Specs[p.Pixel]; ok {
			s["pattern"] = spec.IDPattern.String()
		}
	}
	desc := p.Description
	if p.Kind == KindRich {
		desc += " HTML is sanitized with the krewire/ui#9 allow-list before rendering."
	}
	s["description"] = desc
	return s
}
