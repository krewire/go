package landing

import (
	"bytes"
	"fmt"
	"html/template"
	"strconv"
	"strings"
	"unicode"

	"github.com/krewire/ui/web/widget"
	"pkg.krewire.com/go/web/server/pixel"
)

func (r *Renderer) list(st *renderState, secs []Section, prefix string) (template.HTML, error) {
	var b strings.Builder
	for i, s := range secs {
		h, err := r.section(st, s, prefix+"-"+strconv.Itoa(i))
		if err != nil {
			return "", err
		}
		if h != "" {
			b.WriteString(string(h))
			b.WriteByte('\n')
		}
	}
	return template.HTML(b.String()), nil // renderer-produced from escaped templates
}

func (r *Renderer) section(st *renderState, s Section, autoID string) (template.HTML, error) {
	if !s.Visibility.visible(st.req.Viewer) {
		return "", nil
	}
	t, ok := r.opts.Registry.Lookup(s.Type)
	if !ok {
		if !r.opts.Preview {
			return "", nil
		}
		var buf bytes.Buffer
		if err := placeholderTemplate.Execute(&buf, s.Type); err != nil {
			return "", err
		}
		return template.HTML(buf.String()), nil
	}
	id := s.ID
	if id == "" {
		id = autoID
	}
	data := map[string]any{"Id": id}
	if s.Visibility.Device == "desktop" || s.Visibility.Device == "mobile" {
		data["VisibleOn"] = s.Visibility.Device
	}
	for _, spec := range t.Props {
		if v, ok := s.Props[spec.Name]; ok {
			if cv, ok := r.convert(st, spec, v); ok {
				data[exportName(spec)] = cv
			}
		}
	}
	if t.Type == "order_form" {
		data["Action"] = r.opts.OrderAction
	}
	r.tracking(st, t, s, data, id)
	switch t.Children {
	case ChildrenBody:
		body, err := r.list(st, s.Children, id)
		if err != nil {
			return "", err
		}
		data["Body"] = body
	case ChildrenItems:
		var items []any
		visible := 0
		for _, c := range s.Children {
			if c.Visibility.visible(st.req.Viewer) {
				visible++
			}
		}
		for i, c := range s.Children {
			h, err := r.section(st, c, id+"-"+strconv.Itoa(i))
			if err != nil {
				return "", err
			}
			if h == "" {
				continue
			}
			label, _ := c.Props["label"].(string)
			if label == "" {
				label = fmt.Sprintf("%d of %d", len(items)+1, visible)
			}
			items = append(items, map[string]any{"Label": label, "Content": h})
		}
		if len(items) == 0 {
			return "", nil
		}
		data["Items"] = items
	}
	if t.Type == "template" {
		body, ok, err := r.template(st, s, id)
		if err != nil || !ok {
			return "", err
		}
		data["Body"] = body
	}
	var buf bytes.Buffer
	if err := r.tpls[t.Component].Execute(&buf, data); err != nil {
		return "", fmt.Errorf("landing: render %s: %w", t.Component, err)
	}
	st.used[t.Component] = true
	return template.HTML(buf.String()), nil
}

// template renders the saved block of a template section. A block that
// includes itself, directly or not, renders nothing the second time.
func (r *Renderer) template(st *renderState, s Section, id string) (template.HTML, bool, error) {
	tid, _ := s.Props["templateId"].(string)
	if r.opts.Templates == nil || tid == "" || st.templates[tid] {
		return "", false, nil
	}
	secs, err := r.opts.Templates.Template(st.ctx, st.req.Tenant, tid)
	if err != nil {
		return "", false, nil
	}
	clean, _ := r.opts.Registry.Validate(Page{SchemaVersion: SchemaVersion, Title: tid, Sections: secs})
	st.templates[tid] = true
	defer delete(st.templates, tid)
	body, err := r.list(st, clean.Sections, id)
	return body, err == nil && body != "", err
}

func (r *Renderer) convert(st *renderState, spec Prop, v any) (any, bool) {
	switch spec.Kind {
	case KindBool:
		b, ok := v.(bool)
		return b, ok && b
	case KindRich:
		s, _ := v.(string)
		return widget.SanitizeHTML(s), s != ""
	case KindURL:
		s, _ := v.(string)
		return s, SafeResourceURL(s)
	case KindLink:
		m, _ := v.(map[string]any)
		return r.href(st, m), m != nil
	case KindList:
		list, _ := v.([]any)
		out := make([]any, 0, len(list))
		for _, it := range list {
			obj, _ := it.(map[string]any)
			item := map[string]any{}
			for _, f := range spec.Item {
				if fv, ok := obj[f.Name]; ok {
					if cv, ok := r.convert(st, f, fv); ok {
						item[exportName(f)] = cv
					}
				}
			}
			out = append(out, item)
		}
		return out, len(out) > 0
	default:
		s, ok := v.(string)
		return s, ok && s != ""
	}
}

// href resolves a validated link object. Manual URLs are checked again and
// unresolvable targets fall back to FallbackHref.
func (r *Renderer) href(st *renderState, m map[string]any) string {
	l := Link{}
	l.Kind, _ = m["kind"].(string)
	l.Target, _ = m["target"].(string)
	l.URL, _ = m["url"].(string)
	href := ""
	if l.Kind == LinkURL {
		href = l.URL
	} else if h, ok := r.opts.Links.ResolveLink(st.ctx, st.req.Tenant, l); ok {
		href = h
	}
	if safe, ok := SafeURL(href); ok {
		return safe
	}
	return FallbackHref
}

// tracking resolves the pixel IDs of buttons and forms that fire an event
// (element, then page, then store) into their pixel props, which the ui
// components render as data-px-* attributes, and records the element
// for the pixel plan.
func (r *Renderer) tracking(st *renderState, t *SectionType, s Section, data map[string]any, id string) {
	apply := func(raw, out map[string]any, ref, trigger string) {
		ev, _ := raw["event"].(string)
		if ev == "" {
			return
		}
		str := func(k string) string { v, _ := raw[k].(string); return v }
		own := pixel.Set{Meta: str("pixelMeta"), TikTok: str("pixelTiktok"), GoogleAds: str("pixelGoogleAds")}
		delete(out, "PixelMeta")
		delete(out, "PixelTiktok")
		delete(out, "PixelGoogleAds")
		for _, c := range pixel.Resolve(st.req.Pixels, st.page, own) {
			out[map[pixel.Platform]string{pixel.Meta: "PixelMeta", pixel.TikTok: "PixelTiktok", pixel.GoogleAds: "PixelGoogleAds"}[c.Platform]] = c.ID
		}
		st.elements = append(st.elements, pixel.Element{Ref: ref, Trigger: trigger, Event: pixel.Event(ev), Pixels: own})
	}
	if _, ok := t.Prop("event"); ok {
		apply(s.Props, data, "#"+id, "submit")
	}
	for _, spec := range t.Props {
		if spec.Kind != KindList || !hasItemProp(spec, "event") {
			continue
		}
		raw, _ := s.Props[spec.Name].([]any)
		out, _ := data[exportName(spec)].([]any)
		for i := range out {
			ro, _ := raw[i].(map[string]any)
			oo, _ := out[i].(map[string]any)
			if ro != nil && oo != nil {
				apply(ro, oo, fmt.Sprintf("#%s/%s/%d", id, spec.Name, i), "click")
			}
		}
	}
}

func hasItemProp(p Prop, name string) bool {
	for _, f := range p.Item {
		if f.Name == name {
			return true
		}
	}
	return false
}

// exportName is the template field a prop renders into: As or Name, with an
// upper-case first letter (the spelling desugared .kiw templates read).
func exportName(p Prop) string {
	n := p.As
	if n == "" {
		n = p.Name
	}
	rs := []rune(n)
	rs[0] = unicode.ToUpper(rs[0])
	return string(rs)
}
