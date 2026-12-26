package grocery

import (
	"regexp"
	"slices"
	"strings"
)

// canonical gives the wordings of one purchase the same name: "yellow onions,
// diced" is an onion. What it doesn't know stays its own item: buying a thing
// twice is a smaller mistake than leaving one out.
func canonical(name string) string {
	plain := unprepared(name)
	s := wording(plain)
	switch { // wording leaves out the "fresh" and "leaf" that tell these apart
	case s == "coriander" && strings.Contains(plain, "fresh"):
		s = "cilantro"
	case s == "basil" && strings.Contains(plain, "lea") && !strings.Contains(plain, "dried"):
		s = "fresh basil"
	}
	for range 2 { // a synonym may need its extras taken off, and the reverse
		if x, ok := alsoCalled[s]; ok {
			s = x
		}
		s = withoutExtras(s)
	}
	return s
}

var (
	brackets = regexp.MustCompile(`\s*\(([^)]*)\)`)
	form     = regexp.MustCompile(`\b(canned|frozen|dried|dry|smoked|ground|pickled|powdered|cooked)\b`)
	// Said after a comma, these are about the cooking.
	aside = regexp.MustCompile(`^(cut|for|to|at|plus|or|about|if|divided|optional|room|preferably|such as|as needed)\b`)
	fruit = regexp.MustCompile(`^(juice|zest) (?:of|from) (?:an? |one |\d+ )?(lemon|lime|orange)s?$`)
)

// What a recipe has you do to a food at home. The words are foods that are
// sold that way, as something else: sliced almonds, a can of diced tomatoes.
var prep = map[string][]string{
	"chopped": {"tomato", "clam", "ham"}, "diced": {"tomato", "chili", "ham", "pimento"}, "peeled": {"tomato"},
	"sliced": {"almond", "turkey", "ham", "bread", "peach", "pineapple"}, "slivered": {"almond"},
	"shredded": {"coconut", "chicken", "beef", "pork", "turkey", "wheat"}, "grated": {"coconut"},
	"minced": {"beef", "pork", "turkey", "chicken", "lamb", "veal", "meat", "clam"}, "cubed": {"steak", "beef", "pork"},
	"toasted": {"oil", "coconut", "bread"}, "melted": nil, "softened": nil, "crumbled": nil, "deveined": nil, "seeded": {"bread"},
	"halved": nil, "quartered": nil, "rinsed": nil, "drained": nil, "beaten": nil, "squeezed": nil, "juiced": nil, "torn": nil,
	"trimmed": nil, "thawed": nil, "defrosted": nil, "packed": nil, "pitted": nil, "finely": nil, "thinly": nil, "roughly": nil,
	"coarsely": nil, "lightly": nil, "uncooked": nil,
}

// unprepared leaves out the kitchen work: "scallions, thinly sliced".
func unprepared(name string) string {
	name = strings.ToLower(strings.TrimSpace(name))
	name = brackets.ReplaceAllStringFunc(name, func(b string) string {
		if form.MatchString(b) { // "tomatoes (canned)"
			return ", " + strings.Trim(b, " ()")
		}
		return ""
	})
	parts := strings.Split(name, ",")
	all := strings.Fields(letters.Replace(strings.Join(parts, " ")))
	for i, w := range all {
		all[i] = singular(w)
	}
	var out []string
	for n, part := range parts {
		part = strings.TrimSpace(part)
		if n > 0 && aside.MatchString(part) {
			continue
		}
		words := strings.Fields(letters.Replace(part))
		drop := func(i int) bool {
			if i < 0 || i >= len(words) {
				return false
			}
			but, ok := prep[words[i]]
			if !ok {
				return false
			}
			for _, food := range but {
				// "Tomatoes, diced" are fresh ones; "chicken, shredded" isn't raw.
				if slices.Contains(all, food) && (n == 0 || food != "tomato" && food != "ham") && !slices.Contains(all, "cherry") && !slices.Contains(all, "grape") {
					return false
				}
			}
			return true
		}
		var keep []string
		for i, w := range words {
			if !drop(i) && !(w == "and" && (drop(i-1) || drop(i+1))) {
				keep = append(keep, w)
			}
		}
		if len(keep) > 0 {
			out = append([]string{strings.Join(keep, " ")}, out...) // "onion, red"
		}
	}
	if len(out) == 0 {
		return name
	}
	return strings.Join(out, " ")
}

// Other names for the same purchase, beyond the plain ones in synonyms.
var alsoCalled = map[string]string{
	"eschalot": "shallot", "cooking onion": "onion", "crushed garlic": "garlic", "dill weed": "dill", "chick pea": "chickpea", "capsicum": "bell pepper", "sweet pepper": "bell pepper",
	"red capsicum": "red bell pepper", "red sweet pepper": "red bell pepper", "green capsicum": "green bell pepper",
	"cannellini": "cannellini bean", "cannelini bean": "cannellini bean", "white kidney bean": "cannellini bean",
	"beef mince": "ground beef", "ground chuck": "ground beef", "minced turkey": "ground turkey", "turkey mince": "ground turkey",
	"minced pork": "ground pork", "pork mince": "ground pork", "minced chicken": "ground chicken", "chicken mince": "ground chicken",
	"minced lamb": "ground lamb", "lamb mince": "ground lamb",
	"chuck roast": "beef chuck", "beef chuck roast": "beef chuck", "beef flank steak": "flank steak",
	"parmigiano reggiano": "parmesan", "parmigiano reggiano cheese": "parmesan", "parmigiano": "parmesan", "parmesean cheese": "parmesan",
	"chevre": "goat cheese", "veggie broth": "vegetable broth",
	"double cream": "heavy cream", "whipping cream": "heavy cream", "heavy whipping cream": "heavy cream",
	"evoo": "olive oil", "soya sauce": "soy sauce", "long grain rice": "white rice",
	"gold potato": "yukon gold potato", "yellow potato": "yukon gold potato", "yukon potato": "yukon gold potato",
	"baking potato": "russet potato", "yam": "sweet potato", "egg plant": "eggplant", "rocket": "arugula",
	"romaine": "romaine lettuce", "crimini mushroom": "cremini mushroom", "baby bella mushroom": "cremini mushroom",
	"baby bella": "cremini mushroom", "string bean": "green bean", "haricot vert": "green bean", "haricots vert": "green bean",
	"sweetcorn": "corn", "sweet corn": "corn", "corn kernel": "corn", "frozen corn kernel": "frozen corn",
	"beetroot": "beet", "pak choi": "bok choy", "mangetout": "snow pea", "serrano chili pepper": "serrano",
	"chili flake": "red pepper flake", "red chili flake": "red pepper flake",
	"crushed red pepper": "red pepper flake", "crushed red pepper flake": "red pepper flake", "pepper": "black pepper",
	"kosher salt": "salt", "sea salt": "salt", "table salt": "salt", "ap flour": "flour",
	"confectioner sugar": "powdered sugar", "icing sugar": "powdered sugar", "caster sugar": "sugar", "cane sugar": "sugar",
	"cornflour": "cornstarch", "bicarb soda": "baking soda", "bicarbonate of soda": "baking soda",
	"bread crumb": "breadcrumb", "panko bread crumb": "panko", "panko breadcrumb": "panko",
	"cider vinegar": "apple cider vinegar", "rice wine vinegar": "rice vinegar", "balsamic": "balsamic vinegar",
	"dijon": "dijon mustard", "mayo": "mayonnaise", "half & half": "half and half", "worcestershire": "worcestershire sauce",
	"sriracha sauce": "sriracha", "hot pepper sauce": "hot sauce", "catsup": "ketchup", "tomato ketchup": "ketchup",
	"tomato puree paste": "tomato paste",
}

// extras are words that change nothing about buying that food. Only for the
// foods named here: light coconut milk and dried black beans are other things.
var extras = func() map[string][]string {
	out := map[string][]string{}
	for _, x := range [][2]string{
		{"chicken breast|chicken thigh", "boneless skinless half fillet free range"},
		{"beef chuck", "boneless"}, {"ground beef|ground turkey|ground pork|ground chicken|ground lamb", "lean extra"},
		{"salmon|cod", "wild caught center cut fillet skinless boneless skin on"}, {"shrimp", "raw jumbo shell off tail"},
		{"bacon", "thick cut"}, {"italian sausage", "mild"},
		{"black bean|pinto bean|cannellini bean|white bean|chickpea|coconut milk|tomato paste|tomato sauce|diced tomato|crushed tomato", "canned"},
		{"kidney bean", "canned dark red"}, {"diced tomato", "canned petite"},
		{"coconut milk", "canned full fat unsweetened"}, {"yogurt", "plain natural full fat"}, {"greek yogurt", "plain full fat"},
		{"milk", "whole"}, {"egg", "free range cage extra"}, {"butter", "cold"}, {"feta", "crumble"},
		{"soy sauce", "low reduced less sodium light lite"}, {"olive oil", "extra virgin"}, {"sesame oil", "toasted dark"},
		{"white rice|brown rice", "long grain dry"}, {"jasmine rice|basmati rice", "dry dried white steamed"}, {"quinoa|farro|couscous", "dry dried"},
		{"lentil|red lentil|green lentil", "dry dried split"},
		{"spaghetti|penne|linguine|fettuccine|rigatoni|orzo|macaroni", "dry dried pasta noodle rigate"},
		{"tomato", "vine ripened on the"}, {"green onion", "top"}, {"parsley", "curly"}, {"cucumber", "english hothouse"},
		{"spinach|arugula", "baby leaf"}, {"thai basil", "leaf"}, {"avocado", "slice"}, {"frozen spinach", "chopped"}, {"kale", "curly leaf"}, {"mushroom", "white button"},
		{"bok choy", "baby"}, {"pea", "frozen green petite"}, {"corn tortilla", "yellow"},
		{"salt", "coarse fine kosher sea"}, {"black pepper", "cracked"}, {"red pepper flake", "dried"}, {"flour", "unbleached all purpose"},
		{"brown sugar", "light dark"}, {"breadcrumb", "dry dried"}, {"rice vinegar", "unseasoned"}, {"tofu", "firm extra"},
		{"peanut butter", "creamy smooth"}, {"honey", "raw runny"}, {"maple syrup", "pure"},
	} {
		for _, food := range strings.Split(x[0], "|") {
			out[food] = append(out[food], strings.Fields(x[1])...)
		}
	}
	return out
}()

var extraFoods = func() []string {
	var out []string
	for f := range extras {
		out = append(out, f)
	}
	slices.Sort(out) // the same answer every time
	return out
}()

func withoutExtras(s string) string {
	words := strings.Fields(s)
	if len(words) < 2 || extras[s] != nil {
		return s
	}
	for _, food := range extraFoods {
		want := strings.Fields(food)
		var rest []string
		for _, w := range words {
			if !slices.Contains(want, w) && slices.Contains(extras[food], w) {
				continue
			}
			rest = append(rest, w)
		}
		if slices.Equal(rest, want) {
			return food
		}
	}
	return s
}

// Parsers leave the unit in the name: "bunch scallions", "head broccoli".
var inName = map[string]string{"bunch": "bunch", "bunches": "bunch", "head": "head", "heads": "head", "sprig": "sprig",
	"sprigs": "sprig", "stalk": "stalk", "stalks": "stalk", "can": "can", "cans": "can", "block": "block", "blocks": "block"}

// unitInName splits "can black beans" into its unit and the food.
func unitInName(name string) (string, string) {
	w, rest, ok := strings.Cut(name, " ")
	unit := inName[w]
	switch {
	case !ok || unit == "" || rest == "cheese":
		return "", name
	case unit == "can":
		return unit, "canned " + rest
	}
	return unit, rest
}

// isFresh: "basil" with the note "fresh, chopped", or by the sprig, isn't
// the jar of dried basil.
func isFresh(a amount, note string) bool {
	if a.kind == count && (a.unit == "sprig" || a.unit == "bunch") {
		return true
	}
	words := strings.FieldsFunc(strings.ToLower(note), func(r rune) bool { return r < 'a' || r > 'z' })
	return (slices.Contains(words, "fresh") || slices.Contains(words, "freshly")) && !slices.Contains(words, "or") && !slices.Contains(words, "dried")
}
