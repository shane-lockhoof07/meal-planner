package grocery

import (
	"html"
	"regexp"
	"strings"
)

// never is the foods the household always has: they aren't even something to
// check at home.
type never map[string]bool

func neverBuy(foods []string) never {
	n := never{}
	for _, f := range foods {
		n[canonical(f)] = true
	}
	return n
}

var (
	both = regexp.MustCompile(`\s*(?:,|&|\+|\band\b)\s*`)
	// What comes around the food in a line that's only text.
	around = regexp.MustCompile(`^[\d\s./¼½¾⅓⅔⅛-]*(?:(?:teaspoons?|tsp|tablespoons?|tbsp|pinch(?:es)?|dash(?:es)?|generous|big|good|a|an|of|each)\b\.?\s*)*|[\s,]*(?:to taste|as needed|as desired|for seasoning|to season)\.?$`)
)

// has: is the line only about foods never to buy? "Salt and pepper" is.
func (n never) has(l *line) bool {
	if len(n) == 0 {
		return false
	}
	for _, a := range l.amounts {
		if a.kind == count && a.unit == "" && l.key == "food:black pepper" {
			return false // "2 peppers" are vegetables
		}
	}
	if n[strings.TrimPrefix(l.key, "food:")] {
		return true
	}
	name := strings.ToLower(l.name)
	if l.unparsed {
		if name != "" && name[0] >= '0' && name[0] <= '9' && strings.Contains(name, "peppers") {
			return false
		}
		name = around.ReplaceAllString(name, "")
	}
	for _, part := range both.Split(name, -1) {
		if !n[canonical(part)] {
			return false
		}
	}
	return true
}

// checklist is a list whose lines can each be ticked in Vikunja.
func checklist(xs []string) string {
	var b strings.Builder
	b.WriteString(`<ul data-type="taskList">`)
	for _, x := range xs {
		b.WriteString(box(false) + "<div><p>" + html.EscapeString(x) + "</p></div></li>")
	}
	return b.String() + "</ul>"
}

func box(ticked bool) string {
	if ticked {
		return `<li data-checked="true" data-type="taskItem"><label><input type="checkbox" checked="checked"><span></span></label>`
	}
	return `<li data-checked="false" data-type="taskItem"><label><input type="checkbox"><span></span></label>`
}

var (
	boxes  = regexp.MustCompile(`(?s)<li\b([^>]*)>(.*?)</li>`)
	markup = regexp.MustCompile(`<[^>]*>`)
)

// KeepTicks gives a new checklist the ticks somebody put in the old one. They
// stay when the amount changes: what's at home is still at home.
func KeepTicks(old, new string) string {
	food := func(item string) string {
		text := strings.Join(strings.Fields(html.UnescapeString(markup.ReplaceAllString(item, " "))), " ")
		if i := strings.LastIndex(text, ", "); i > 0 && strings.ContainsAny(text[i:], "0123456789") {
			text = text[:i]
		}
		return strings.ToLower(text)
	}
	ticked := map[string]bool{}
	for _, m := range boxes.FindAllStringSubmatch(old, -1) {
		if strings.Contains(m[1], `data-checked="true"`) {
			ticked[food(m[2])] = true
		}
	}
	if len(ticked) == 0 {
		return new
	}
	return boxes.ReplaceAllStringFunc(new, func(li string) string {
		m := boxes.FindStringSubmatch(li)
		if !strings.Contains(m[1], `data-type="taskItem"`) || !ticked[food(m[2])] {
			return li
		}
		return box(true) + strings.TrimPrefix(li, box(false))
	})
}
