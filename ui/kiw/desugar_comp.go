package kiw

import (
	"fmt"
	"html"
	"regexp"
	"strconv"
	"strings"
)

const compNamePattern = `(?:[a-zA-Z_][a-zA-Z0-9_-]*:)?[A-Z][a-zA-Z0-9_]*(?:\.[A-Z][a-zA-Z0-9_]*)*(?::[a-zA-Z0-9_-]+)?`

var (
	selfClosingCompRe = regexp.MustCompile(`(?s)<(` + compNamePattern + `)([^>]*?)\s*/>`)
	openCompTagRe     = regexp.MustCompile(`<(` + compNamePattern + `)([^>]*)>`)
	mustacheCompRe    = regexp.MustCompile(`{{\s*component\s+"([^"]+)"(?:\s+([^{}]+))?\s*}}`)
	mustacheMountRe   = regexp.MustCompile(`{{\s*mount(Svelte|Vue)?\s+"([^"]+)"\s+"([^"]+)"(?:\s+([^{}]+))?\s*}}`)
	compAttrRe        = regexp.MustCompile("([a-zA-Z_:][-a-zA-Z0-9_:.]*)(?:\\s*=\\s*(?:\"([^\"]*)\"|'([^']*)'|\\{([^}]*)\\}|([^\\s\"'=<>`]+)))?")
	namedSlotRe       = regexp.MustCompile(`(?s)<(?:template|div|section|svelte:fragment)\s+slot=["']([a-zA-Z0-9_-]+)["']>([\s\S]*?)</(?:template|div|section|svelte:fragment)>`)
	namedSlotTagRe    = regexp.MustCompile(`(?s)<slot\s+name=["']([a-zA-Z0-9_-]+)["']>([\s\S]*?)</slot>`)
	namedSlotElemRe   = regexp.MustCompile(`(?s)<slot:([a-zA-Z0-9_-]+)>([\s\S]*?)</slot:([a-zA-Z0-9_-]+)>`)
)

func isNumeric(s string) bool {
	if _, err := strconv.Atoi(s); err == nil {
		return true
	}
	if _, err := strconv.ParseFloat(s, 64); err == nil {
		return true
	}
	return false
}

func desugarComponent(name, attrStr, bodyContent, raw string) (string, ComponentCall) {
	return desugarComponentScoped(name, attrStr, bodyContent, raw, nil, nil)
}

func desugarComponentScoped(name, attrStr, bodyContent, raw string, loopVars map[string]bool, cm *commentMask) (string, ComponentCall) {
	var frameworkMode string
	if colonIdx := strings.Index(name, ":"); colonIdx > 0 {
		fw := strings.ToLower(name[colonIdx+1:])
		if fw == "svelte" || fw == "vue" || fw == "wasm" || fw == "react" || fw == "preact" {
			name = name[:colonIdx]
			frameworkMode = fw
		}
	}

	call := ComponentCall{
		Name:      name,
		Framework: frameworkMode,
		Props:     make(map[string]string),
		Raw:       raw,
	}

	trimmedAttr := strings.TrimSpace(attrStr)
	trimmedBody := strings.TrimSpace(bodyContent)

	if trimmedAttr == "" && trimmedBody == "" {
		return fmt.Sprintf(`{{component %q}}`, name), call
	}

	if trimmedAttr == "." && trimmedBody == "" {
		call.Props["."] = "."
		return fmt.Sprintf(`{{component %q .}}`, name), call
	}

	if strings.HasPrefix(trimmedAttr, "(dict") && trimmedBody == "" {
		return fmt.Sprintf(`{{component %q %s}}`, name, trimmedAttr), call
	}

	var dictPairs []string
	cleanAttr := attrStr
	var hydrateMode string
	if trimmedAttr != "" {
		punned := punnedPropRe.FindAllStringSubmatch(attrStr, -1)
		for _, pm := range punned {
			propName := pm[1]
			if propName == "true" || propName == "false" || propName == "nil" {
				continue
			}
			ref := "." + propName
			if loopVars != nil && loopVars[propName] {
				ref = "$" + propName
			} else if len(loopVars) > 0 {
				ref = "$." + propName
			}
			call.Props[propName] = ref
			dictPairs = append(dictPairs, fmt.Sprintf("%q %s", propName, ref))
		}
		cleanAttr = punnedPropRe.ReplaceAllStringFunc(cleanAttr, func(m string) string {
			sub := punnedPropRe.FindStringSubmatch(m)
			if len(sub) > 1 && (sub[1] == "true" || sub[1] == "false" || sub[1] == "nil") {
				return m
			}
			return " "
		})
	}

	if strings.TrimSpace(cleanAttr) != "" {
		matches := compAttrRe.FindAllStringSubmatch(cleanAttr, -1)
		for _, sm := range matches {
			if len(sm) < 2 || strings.TrimSpace(sm[1]) == "" {
				continue
			}
			key := sm[1]

			// Check for hydration directives (e.g. client:load, client:idle, client:visible, client:hydrate="load", hydrate="load")
			switch key {
			case "client:load":
				hydrateMode = "load"
				continue
			case "client:idle":
				hydrateMode = "idle"
				continue
			case "client:visible":
				hydrateMode = "visible"
				continue
			case "client:svelte":
				frameworkMode = "svelte"
				if hydrateMode == "" {
					hydrateMode = "load"
				}
				continue
			case "client:vue":
				frameworkMode = "vue"
				if hydrateMode == "" {
					hydrateMode = "load"
				}
				continue
			case "client:framework":
				v := ""
				if len(sm) > 2 && sm[2] != "" {
					v = sm[2]
				} else if len(sm) > 3 && sm[3] != "" {
					v = sm[3]
				} else if len(sm) > 5 && sm[5] != "" {
					v = sm[5]
				}
				frameworkMode = strings.ToLower(v)
				if hydrateMode == "" {
					hydrateMode = "load"
				}
				continue
			case "client:hydrate", "hydrate":
				v := ""
				if len(sm) > 2 && sm[2] != "" {
					v = sm[2]
				} else if len(sm) > 3 && sm[3] != "" {
					v = sm[3]
				} else if len(sm) > 5 && sm[5] != "" {
					v = sm[5]
				}
				if v == "" {
					v = "load"
				}
				hydrateMode = v
				continue
			}

			// boolean flag without explicit value (e.g. <Navbar ShowSidebarToggle />)
			if (len(sm) < 3 || (sm[2] == "" && sm[3] == "" && sm[4] == "" && sm[5] == "")) && !strings.Contains(sm[0], "=") {
				call.Props[key] = "true"
				dictPairs = append(dictPairs, fmt.Sprintf("%q true", key))
				continue
			}

			val := ""
			isExpr := false
			if len(sm) > 2 && sm[2] != "" {
				val = sm[2]
				if strings.HasPrefix(val, "{{") && strings.HasSuffix(val, "}}") {
					val = strings.TrimSpace(val[2 : len(val)-2])
					isExpr = true
				} else if strings.HasPrefix(val, "{") && strings.HasSuffix(val, "}") {
					val = strings.TrimSpace(val[1 : len(val)-1])
					isExpr = true
					if funcCallRe.MatchString(val) {
						val = "(" + desugarInfixExpr(val, loopVars) + ")"
					} else if identPathRe.MatchString(val) && !strings.HasPrefix(val, ".") && !strings.HasPrefix(val, "$") && val != "true" && val != "false" {
						val = toGoField(val, loopVars)
					}
				}
			} else if len(sm) > 3 && sm[3] != "" {
				val = sm[3]
			} else if len(sm) > 4 && sm[4] != "" {
				val = strings.TrimSpace(sm[4])
				isExpr = true
				if funcCallRe.MatchString(val) {
					val = "(" + desugarInfixExpr(val, loopVars) + ")"
				} else if identPathRe.MatchString(val) && !strings.HasPrefix(val, ".") && !strings.HasPrefix(val, "$") && val != "true" && val != "false" {
					val = toGoField(val, loopVars)
				}
			} else if len(sm) > 5 && sm[5] != "" {
				val = sm[5]
				if val == "true" || val == "false" || isNumeric(val) || strings.HasPrefix(val, ".") || strings.HasPrefix(val, "$") {
					isExpr = true
				}
			}

			if !isExpr {
				val = html.UnescapeString(val)
			}
			call.Props[key] = val
			if isExpr {
				dictPairs = append(dictPairs, fmt.Sprintf("%q %s", key, val))
			} else if val == "true" || val == "false" || isNumeric(val) {
				dictPairs = append(dictPairs, fmt.Sprintf("%q %s", key, val))
			} else {
				dictPairs = append(dictPairs, fmt.Sprintf("%q %q", key, val))
			}
		}
	}

	if trimmedBody != "" {
		// Extract named slots (<div slot="xyz">...</div>, <slot name="xyz">...</slot>, <slot:xyz>...</slot:xyz>)
		for _, re := range []*regexp.Regexp{namedSlotRe, namedSlotTagRe, namedSlotElemRe} {
			matches := re.FindAllStringSubmatch(trimmedBody, -1)
			for _, ns := range matches {
				if re == namedSlotElemRe && len(ns) > 3 && ns[1] != ns[3] {
					continue
				}
				slotName := slotFieldName(ns[1])
				slotContent := strings.TrimSpace(ns[2])
				if desugared := desugarScoped(slotContent, loopVars, false, cm); desugared != "" {
					slotContent = desugared
				}
				slotContent = cm.restore(slotContent)
				call.Props[slotName] = slotContent
				dictPairs = append(dictPairs, fmt.Sprintf("%q %q", slotName, slotContent))
			}
			trimmedBody = strings.TrimSpace(re.ReplaceAllString(trimmedBody, ""))
		}

		if trimmedBody != "" {
			// A component may contain other components (<Breadcrumb><BreadcrumbItem/></Breadcrumb>).
			// The body is embedded below as a quoted string literal, so a child tag
			// left un-desugared would reach the browser as literal text instead of a
			// component call. Desugar the children first.
			if desugared := desugarScoped(trimmedBody, loopVars, false, cm); desugared != "" {
				trimmedBody = desugared
			}
			trimmedBody = cm.restore(trimmedBody)
			call.Props["Body"] = trimmedBody
			dictPairs = append(dictPairs, fmt.Sprintf("%q %q", "Body", trimmedBody))
		}
	}

	if frameworkMode != "" || hydrateMode != "" {
		if hydrateMode == "" {
			hydrateMode = "load"
		}
		call.Hydrate = hydrateMode
		call.Framework = frameworkMode

		var mountHelper string
		switch frameworkMode {
		case "svelte":
			mountHelper = "mountSvelte"
		case "vue":
			mountHelper = "mountVue"
		default:
			mountHelper = "mount"
		}

		if len(dictPairs) == 0 {
			return fmt.Sprintf(`{{%s %q %q (dict)}}`, mountHelper, name, hydrateMode), call
		}
		return fmt.Sprintf(`{{%s %q %q (dict %s)}}`, mountHelper, name, hydrateMode, strings.Join(dictPairs, " ")), call
	}

	if len(dictPairs) == 0 {
		return fmt.Sprintf(`{{component %q}}`, name), call
	}
	return fmt.Sprintf(`{{component %q (dict %s)}}`, name, strings.Join(dictPairs, " ")), call
}

func findMatchingCloseTag(s, tagName string) int {
	closeTag := "</" + tagName + ">"
	openTagPrefix := "<" + tagName
	depth := 1
	idx := 0
	for depth > 0 && idx < len(s) {
		nextClose := strings.Index(s[idx:], closeTag)
		if nextClose == -1 {
			return -1
		}
		nextOpen := strings.Index(s[idx:], openTagPrefix)
		if nextOpen != -1 && nextOpen < nextClose {
			afterOpen := idx + nextOpen + len(openTagPrefix)
			if afterOpen < len(s) {
				c := s[afterOpen]
				if c == ' ' || c == '\t' || c == '\n' || c == '\r' || c == '>' || c == '/' {
					gtIdx := strings.IndexByte(s[afterOpen:], '>')
					if gtIdx != -1 {
						insideTag := strings.TrimSpace(s[afterOpen : afterOpen+gtIdx])
						if !strings.HasSuffix(insideTag, "/") {
							depth++
						}
						idx = afterOpen + gtIdx + 1
						continue
					}
				}
			}
			idx += nextOpen + len(openTagPrefix)
			continue
		}
		depth--
		if depth == 0 {
			return idx + nextClose
		}
		idx += nextClose + len(closeTag)
	}
	return -1
}

func desugarPairedComponents(src string, loopVars map[string]bool, pad bool, cm *commentMask) string {
	res := src
	for {
		m := openCompTagRe.FindStringSubmatchIndex(res)
		if m == nil {
			break
		}
		tagName := res[m[2]:m[3]]
		attrStr := res[m[4]:m[5]]

		// Check if it's actually self-closing with slash at end of attrs: <Tag .../>
		trimmedAttr := strings.TrimSpace(attrStr)
		if strings.HasSuffix(trimmedAttr, "/") {
			realAttr := strings.TrimSuffix(trimmedAttr, "/")
			fullTag := res[m[0]:m[1]]
			replacement, _ := desugarComponentScoped(tagName, realAttr, "", fullTag, loopVars, cm)
			res = res[:m[0]] + keepLines(fullTag, replacement, pad) + res[m[1]:]
			continue
		}

		closeTag := "</" + tagName + ">"
		closeIdx := findMatchingCloseTag(res[m[1]:], tagName)
		if closeIdx == -1 {
			// No matching closing tag, treat as self-closing
			fullTag := res[m[0]:m[1]]
			replacement, _ := desugarComponentScoped(tagName, attrStr, "", fullTag, loopVars, cm)
			res = res[:m[0]] + keepLines(fullTag, replacement, pad) + res[m[1]:]
			continue
		}
		closeIdx += m[1]
		bodyContent := res[m[1]:closeIdx]
		fullTag := res[m[0] : closeIdx+len(closeTag)]
		replacement, _ := desugarComponentScoped(tagName, attrStr, bodyContent, fullTag, loopVars, cm)
		res = res[:m[0]] + keepLines(fullTag, replacement, pad) + res[closeIdx+len(closeTag):]
	}
	return res
}
