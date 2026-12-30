package web

import (
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
	"text/template/parse"

	"meal-planner/internal/planner"
)

// A template with a field that isn't there fails only once that part is shown,
// which can be one week in ten. This looks at every part.
func TestTemplatesUseFieldsThatExist(t *testing.T) {
	seen := 0
	for name, tm := range pages {
		c := &fields{t: t, page: name, trees: map[string]*parse.Tree{}, done: map[string]bool{}, seen: &seen}
		for _, x := range tm.Templates() {
			c.trees[x.Name()] = x.Tree
		}
		root := reflect.TypeFor[page]()
		c.list(c.trees[name].Root, root, map[string]reflect.Type{"$": root})
	}
	if seen < 300 {
		t.Errorf("only %d fields were looked at", seen)
	}
}

type fields struct {
	t     *testing.T
	page  string
	trees map[string]*parse.Tree
	done  map[string]bool
	seen  *int
}

// Where the type can't be told (nil), nothing is checked.
func (c *fields) list(l *parse.ListNode, dot reflect.Type, vars map[string]reflect.Type) {
	if l == nil {
		return
	}
	own := map[string]reflect.Type{}
	for k, v := range vars {
		own[k] = v
	}
	for _, n := range l.Nodes {
		switch n := n.(type) {
		case *parse.ActionNode:
			c.pipe(n.Pipe, dot, own, false)
		case *parse.IfNode:
			c.pipe(n.Pipe, dot, own, false)
			c.list(n.List, dot, own)
			c.list(n.ElseList, dot, own)
		case *parse.WithNode:
			c.list(n.List, c.pipe(n.Pipe, dot, own, false), own)
			c.list(n.ElseList, dot, own)
		case *parse.RangeNode:
			c.list(n.List, c.pipe(n.Pipe, dot, own, true), own)
			c.list(n.ElseList, dot, own)
		case *parse.TemplateNode:
			at := c.pipe(n.Pipe, dot, own, false)
			key := n.Name
			if at != nil {
				key += at.String()
			}
			if x := c.trees[n.Name]; x != nil && !c.done[key] {
				c.done[key] = true
				c.list(x.Root, at, map[string]reflect.Type{"$": at})
			}
		}
	}
}

func (c *fields) pipe(p *parse.PipeNode, dot reflect.Type, vars map[string]reflect.Type, each bool) reflect.Type {
	if p == nil {
		return nil
	}
	var out reflect.Type
	for _, cmd := range p.Cmds {
		for i, a := range cmd.Args {
			if x := c.arg(a, dot, vars); i == 0 {
				out = x
			}
		}
	}
	index := reflect.Type(nil)
	if each {
		for out != nil && out.Kind() == reflect.Pointer {
			out = out.Elem()
		}
		if out != nil {
			switch out.Kind() {
			case reflect.Slice, reflect.Array, reflect.Map:
				out, index = out.Elem(), reflect.TypeFor[int]()
			default:
				out = nil
			}
		}
	}
	for i, v := range p.Decl {
		vars[v.Ident[0]] = out
		if each && len(p.Decl) == 2 && i == 0 {
			vars[v.Ident[0]] = index
		}
	}
	return out
}

func (c *fields) arg(n parse.Node, dot reflect.Type, vars map[string]reflect.Type) reflect.Type {
	switch n := n.(type) {
	case *parse.DotNode:
		return dot
	case *parse.FieldNode:
		return c.chain(n.String(), dot, n.Ident)
	case *parse.VariableNode:
		return c.chain(n.String(), vars[n.Ident[0]], n.Ident[1:])
	case *parse.PipeNode:
		return c.pipe(n, dot, vars, false)
	case *parse.ChainNode:
		return c.chain(n.String(), c.arg(n.Node, dot, vars), n.Field)
	case *parse.IdentifierNode:
		if f, ok := funcs[n.Ident]; ok {
			return reflect.TypeOf(f).Out(0)
		}
	}
	return nil
}

func (c *fields) chain(said string, at reflect.Type, names []string) reflect.Type {
	for _, name := range names {
		if at == nil || at.Kind() == reflect.Interface {
			return nil
		}
		*c.seen++
		if m, ok := at.MethodByName(name); ok {
			at = m.Type.Out(0)
			continue
		}
		if m, ok := reflect.PointerTo(at).MethodByName(name); ok {
			at = m.Type.Out(0)
			continue
		}
		for at.Kind() == reflect.Pointer {
			at = at.Elem()
		}
		if at.Kind() == reflect.Map {
			at = at.Elem()
			continue
		}
		var f reflect.StructField
		ok := at.Kind() == reflect.Struct
		if ok {
			f, ok = at.FieldByName(name)
		}
		if !ok {
			c.t.Errorf("page %s: %s: there is no %s in %s", c.page, said, name, at)
			return nil
		}
		at = f.Type
	}
	return at
}

func TestShopBeforeTheWeekBegins(t *testing.T) {
	h := setup(t).h
	for today, want := range map[string]bool{"2026-12-19": true, "2026-12-20": false} {
		w := httptest.NewRecorder()
		h.render(w, 200, "week", page{Title: "Week", Week: "2026-12-20", Today: today, View: &planner.WeekView{Recipes: 9, ShopBy: "Sat 4:10 PM"}})
		if w.Code != 200 || strings.Contains(w.Body.String(), "Shop before Sat 4:10 PM") != want {
			t.Error(today, w.Code, w.Body)
		}
	}
}
