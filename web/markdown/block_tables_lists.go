package markdown

import (
	"fmt"
	"strings"
)

func isSetextUnderline(s string) bool {
	if len(s) < 2 {
		return false
	}
	ch := s[0]
	if ch != '=' && ch != '-' {
		return false
	}
	for i := 1; i < len(s); i++ {
		if s[i] != ch {
			return false
		}
	}
	return true
}

func isTableSeparator(s string) bool {
	trimmed := strings.TrimSpace(s)
	if !strings.Contains(trimmed, "-") || !strings.Contains(trimmed, "|") {
		return false
	}
	cols := splitTableRow(trimmed)
	if len(cols) == 0 {
		return false
	}
	for _, col := range cols {
		clean := strings.Trim(col, " :")
		if clean == "" || strings.Trim(clean, "-") != "" {
			return false
		}
	}
	return true
}

func splitTableRow(s string) []string {
	trimmed := strings.TrimSpace(s)
	trimmed = strings.TrimPrefix(trimmed, "|")
	trimmed = strings.TrimSuffix(trimmed, "|")
	rawCols := strings.Split(trimmed, "|")
	var cols []string
	for _, c := range rawCols {
		cols = append(cols, strings.TrimSpace(c))
	}
	return cols
}

func parseTable(lines []string) (string, int) {
	if len(lines) < 2 {
		return "", 0
	}
	headerCols := splitTableRow(lines[0])
	sepCols := splitTableRow(lines[1])
	if len(headerCols) == 0 || len(sepCols) == 0 {
		return "", 0
	}

	// Determine alignment per column
	aligns := make([]string, len(headerCols))
	for j, col := range sepCols {
		if j >= len(aligns) {
			break
		}
		col = strings.TrimSpace(col)
		hasLeft := strings.HasPrefix(col, ":")
		hasRight := strings.HasSuffix(col, ":")
		if hasLeft && hasRight {
			aligns[j] = "center"
		} else if hasRight {
			aligns[j] = "right"
		} else if hasLeft {
			aligns[j] = "left"
		}
	}

	sb := GetBuffer()
	defer PutBuffer(sb)
	sb.WriteString("<table>\n<thead>\n<tr>\n")
	for j, h := range headerCols {
		sb.WriteString("<th")
		if j < len(aligns) && aligns[j] != "" {
			fmt.Fprintf(sb, ` align="%s"`, aligns[j])
		}
		sb.WriteString(">")
		renderInlines(h, sb)
		sb.WriteString("</th>\n")
	}
	sb.WriteString("</tr>\n</thead>\n")

	// Parse body rows
	var bodyRows [][]string
	i := 2
	for i < len(lines) {
		line := strings.TrimSpace(lines[i])
		if line == "" || !strings.Contains(line, "|") {
			break
		}
		bodyRows = append(bodyRows, splitTableRow(line))
		i++
	}

	if len(bodyRows) > 0 {
		sb.WriteString("<tbody>\n")
		for _, row := range bodyRows {
			sb.WriteString("<tr>\n")
			for j := 0; j < len(headerCols); j++ {
				val := ""
				if j < len(row) {
					val = row[j]
				}
				sb.WriteString("<td")
				if j < len(aligns) && aligns[j] != "" {
					fmt.Fprintf(sb, ` align="%s"`, aligns[j])
				}
				sb.WriteString(">")
				renderInlines(val, sb)
				sb.WriteString("</td>\n")
			}
			sb.WriteString("</tr>\n")
		}
		sb.WriteString("</tbody>\n")
	}
	sb.WriteString("</table>\n")

	return sb.String(), i
}

func parseList(lines []string, ordered bool) (string, int) {
	tag := "ul"
	if ordered {
		tag = "ol"
	}

	var items []string
	i := 0
	re := ulItemRe
	if ordered {
		re = olItemRe
	}

	for i < len(lines) {
		line := lines[i]
		m := re.FindStringSubmatch(line)
		if m == nil {
			break
		}
		items = append(items, m[2])
		i++
	}

	sb := GetBuffer()
	defer PutBuffer(sb)
	fmt.Fprintf(sb, "<%s>\n", tag)
	for _, item := range items {
		// Check for task list item: [ ] or [x]
		itemTrim := strings.TrimSpace(item)
		if strings.HasPrefix(itemTrim, "[ ] ") || strings.HasPrefix(itemTrim, "[x] ") || strings.HasPrefix(itemTrim, "[X] ") {
			checked := !strings.HasPrefix(itemTrim, "[ ] ")
			rest := itemTrim[4:]
			sb.WriteString("<li>")
			if checked {
				sb.WriteString(`<input checked="" disabled="" type="checkbox"> `)
			} else {
				sb.WriteString(`<input disabled="" type="checkbox"> `)
			}
			renderInlines(rest, sb)
			sb.WriteString("</li>\n")
		} else {
			sb.WriteString("<li>")
			renderInlines(item, sb)
			sb.WriteString("</li>\n")
		}
	}
	fmt.Fprintf(sb, "</%s>\n", tag)

	return sb.String(), i
}

func isHTMLBlockStart(s string) bool {
	if !strings.HasPrefix(s, "<") {
		return false
	}
	// Check for common HTML block tags
	lower := strings.ToLower(s)
	blockTags := []string{
		"<div", "<span", "<table", "<p", "<pre", "<script", "<iframe",
		"<header", "<footer", "<nav", "<section", "<article", "<aside",
		"<h1", "<h2", "<h3", "<h4", "<h5", "<h6", "<ul", "<ol", "<li",
		"<blockquote", "<form", "<style", "<button",
	}
	for _, tag := range blockTags {
		if strings.HasPrefix(lower, tag) {
			return true
		}
	}
	return false
}
