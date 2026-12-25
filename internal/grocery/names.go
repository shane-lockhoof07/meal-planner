package grocery

import "strings"

// Mealie often has one thing as several foods: "jalapeño", "jalapeños" and
// "jalapeño pepper". wording gives all of them one name to add them up by;
// canonical goes on from there.
// Only wordings that mean the same purchase belong here: "diced tomato" is
// usually a can, and a red onion isn't just an onion.
func wording(name string) string {
	name = strings.ToLower(strings.TrimSpace(name))
	// "onion, red" is a red onion.
	if a, b, ok := strings.Cut(name, ","); ok {
		name = b + " " + a
	}
	name = strings.TrimPrefix(name, "pinch ")
	var words []string
	fresh := false
	for _, w := range strings.Fields(letters.Replace(name)) {
		w = singular(w)
		if s, ok := spellings[w]; ok {
			w = s
		}
		switch w {
		case "fresh", "freshly":
			fresh = true
		case "small", "medium", "large", "ripe", "organic", "s": // "fillet(s)"
		default:
			words = append(words, w)
		}
	}
	if len(words) == 0 {
		return name
	}
	if n := len(words); n == 2 && (words[1] == "pepper" || words[1] == "chili") && chilies[words[0]] ||
		n > 1 && words[n-1] == "cheese" && cheeses[words[n-2]] {
		words = words[:n-1]
	}
	s := strings.Join(words, " ")
	if strings.HasSuffix(s, " broth") || strings.HasSuffix(s, " stock") {
		s = lowSodium.Replace(strings.TrimSuffix(strings.TrimSuffix(s, " stock"), " broth")) + " broth"
	}
	if x := fishCut.Replace(" " + s + " "); seafood[strings.TrimSpace(x)] {
		s = strings.TrimSpace(x)
	}
	if x := strings.TrimPrefix(strings.TrimSuffix(s, " leaf"), "dried "); driedToo[x] {
		s = x
	} else if x = strings.TrimPrefix(s, "dried "); driedToo[x] { // bay leaf
		s = x
	}
	if x, ok := synonyms[s]; ok {
		s = x
	}
	if fresh && driedToo[s] {
		s = "fresh " + s
	}
	return s
}

var letters = strings.NewReplacer("ñ", "n", "n\u0303", "n", "é", "e", "e\u0301", "e", "è", "e", "ê", "e", "î", "i",
	"û", "u", "ç", "c", "á", "a", "à", "a", "â", "a", "í", "i", "ó", "o", "ú", "u", "ü", "u", "ä", "a", "ö", "o",
	"-", " ", "‑", " ", "(", " ", ")", " ", "'", "", "’", "", ".", "")

var spellings = map[string]string{"chile": "chili", "chilli": "chili", "yoghurt": "yogurt", "filet": "fillet"}

var chilies = set("jalapeno", "serrano", "habanero", "poblano", "anaheim", "cayenne")

var cheeses = set("cheddar", "parmesan", "mozzarella", "feta", "gruyere", "provolone", "ricotta", "mascarpone", "halloumi")

// A bare "thyme" is usually the dried one, so "fresh thyme" stays apart.
var driedToo = set("thyme", "oregano", "basil", "rosemary", "sage", "dill", "tarragon", "marjoram", "bay leaf", "turmeric")

var synonyms = map[string]string{
	"scallion": "green onion", "spring onion": "green onion",
	"yellow onion": "onion", "brown onion": "onion",
	"garbanzo": "chickpea", "garbanzo bean": "chickpea", "chickpea bean": "chickpea",
	"cilantro leaf": "cilantro", "coriander leaf": "cilantro",
	"italian parsley": "parsley", "flat leaf parsley": "parsley", "parsley leaf": "parsley",
	"basil leaf": "fresh basil", "mint leaf": "mint",
	"ginger root": "ginger", "gingerroot": "ginger",
	"minced garlic": "garlic",
	"red pepper":    "red bell pepper", "green pepper": "green bell pepper",
	"yellow pepper": "yellow bell pepper", "orange pepper": "orange bell pepper",
	"courgette": "zucchini", "aubergine": "eggplant", "prawn": "shrimp",
	"plum tomato": "roma tomato",
	"minced beef": "ground beef", "beef mince": "ground beef", "lean ground beef": "ground beef",
	"boneless skinless chicken breast": "chicken breast", "skinless boneless chicken breast": "chicken breast",
	"boneless chicken breast": "chicken breast", "skinless chicken breast": "chicken breast",
	"unsalted butter": "butter", "salted butter": "butter",
	"corn starch": "cornstarch", "all purpose flour": "flour", "plain flour": "flour",
	"ground black pepper": "black pepper",
	"cumin":               "ground cumin", "cumin powder": "ground cumin", "nutmeg": "ground nutmeg", "nutmeg powder": "ground nutmeg",
	"white sugar": "sugar", "granulated sugar": "sugar",
}

var lowSodium = strings.NewReplacer("low sodium ", "", "reduced sodium ", "", "unsalted ", "")

var fishCut = strings.NewReplacer(" skinless", "", " boneless", "", " skin on", "", " fillet", "")

var seafood = set("cod", "salmon", "halibut", "tilapia", "trout", "haddock", "sea bass", "snapper", "mahi mahi", "shrimp", "scallop")

// Juice of which you buy the fruit, and how much one gives, in ml.
var juices = map[string]struct {
	fruit string
	ml    float64
}{"lemon juice": {"lemon", 45}, "lime juice": {"lime", 30}}

// Parts of a fruit, and how many you get from one. Zest (0) comes with the
// fruit bought for its juice, so it adds none of its own.
var parts = map[string]struct {
	fruit string
	per   float64
}{"lemon zest": {"lemon", 0}, "lime zest": {"lime", 0}, "orange zest": {"orange", 0},
	"lemon wedge": {"lemon", 8}, "lime wedge": {"lime", 8}, "orange wedge": {"orange", 8},
	"lemon slice": {"lemon", 8}, "lime slice": {"lime", 8}, "orange slice": {"orange", 8}}

// guessAisle is for foods without a label in Mealie, as its parser makes
// them. Only what decides how an item is treated; "" if it isn't clear.
func guessAisle(same string) string {
	words := strings.Fields(same)
	if len(words) == 0 {
		return ""
	}
	last := words[len(words)-1]
	switch {
	case seafood[same]:
		return "seafood"
	case produce[same]:
		return "produce"
	case same == "baking powder" || same == "cocoa powder" || same == "baking soda" || last == "flour" || last == "sugar" ||
		same == "cornstarch" || same == "vanilla extract" || last == "yeast":
		return "baking"
	case last == "oil" || same == "cooking spray":
		return "oils"
	case last == "broth" || last == "bean" || last == "noodle":
		return ""
	case last == "vinegar" || condiments[same]:
		return "condiments"
	case meats[last] || len(words) > 1 && meats[words[len(words)-2]] && cuts[last]:
		return "meat"
	case words[0] == "ground" || last == "powder" || last == "seasoning" || last == "salt" || last == "paprika" ||
		strings.HasSuffix(same, "pepper flake") || spices[same] || driedToo[same]:
		return "spices"
	}
	return ""
}

var (
	produce = set("jalapeno", "serrano", "habanero", "poblano", "bell pepper", "red bell pepper", "green bell pepper",
		"yellow bell pepper", "orange bell pepper", "onion", "white onion", "red onion", "green onion", "shallot", "garlic",
		"ginger", "lemon", "lime", "cilantro", "parsley", "mint", "tomato", "roma tomato", "potato", "carrot", "celery",
		"zucchini", "eggplant", "cucumber", "avocado", "spinach", "kale", "broccoli", "cauliflower", "cabbage", "mushroom",
		"fresh thyme", "fresh basil", "fresh rosemary", "fresh dill", "fresh sage", "fresh oregano", "fresh tarragon")
	condiments = set("soy sauce", "fish sauce", "hot sauce", "oyster sauce", "worcestershire sauce", "sriracha", "ketchup",
		"mustard", "dijon mustard", "mayonnaise", "honey", "agave", "agave nectar", "maple syrup")
	meats  = set("chicken", "beef", "pork", "turkey", "lamb", "sausage", "bacon")
	cuts   = set("breast", "thigh", "leg", "wing", "drumstick", "chop", "loin", "tenderloin", "shoulder", "steak")
	spices = set("cayenne", "black pepper", "white pepper", "cinnamon", "baharat", "allspice", "garam masala", "zaatar", "sumac", "clove", "cardamom", "cinnamon stick", "cumin seed", "coriander seed", "mustard seed", "fennel seed")
)

// Foods named after the piece they're counted in: 3 "garlic clove" are
// 3 cloves of garlic.
var pieces = map[string]struct{ food, unit string }{
	"garlic clove": {"garlic", "clove"}, "clove garlic": {"garlic", "clove"}, "clove of garlic": {"garlic", "clove"},
	"broccoli floret": {"broccoli", ""}, "broccoli crown": {"broccoli", "head"}, "broccoli head": {"broccoli", "head"},
	"cauliflower floret": {"cauliflower", ""}, "cauliflower head": {"cauliflower", "head"},
	"romaine heart": {"romaine lettuce", "heart"}, "heart of romaine": {"romaine lettuce", "heart"},
	"bacon slice": {"bacon", "slice"}, "bacon strip": {"bacon", "slice"}, "rib celery": {"celery", "stalk"},
	"thyme sprig": {"fresh thyme", "sprig"}, "rosemary sprig": {"fresh rosemary", "sprig"}, "dill sprig": {"fresh dill", "sprig"},
	"celery stalk": {"celery", "stalk"}, "celery rib": {"celery", "stalk"}, "celery stick": {"celery", "stalk"},
}

// Sizes and the like that Mealie may have as a unit: "1 medium" onion is 1.
var justCount = set("small", "medium", "large", "whole", "each")

func set(xs ...string) map[string]bool {
	m := map[string]bool{}
	for _, x := range xs {
		m[x] = true
	}
	return m
}

var singulars = map[string]string{"leaves": "leaf", "loaves": "loaf", "halves": "half", "chilies": "chili", "chillies": "chili",
	"zucchinis": "zucchini", "pepperonis": "pepperoni", "kiwis": "kiwi", "octopuses": "octopus",
	"cookies": "cookie", "brownies": "brownie", "veggies": "veggie", "smoothies": "smoothie", "molasses": "molasses"}

// singular of one lowercase word.
func singular(w string) string {
	if s, ok := singulars[w]; ok {
		return s
	}
	has := func(ends ...string) bool {
		for _, e := range ends {
			if strings.HasSuffix(w, e) {
				return true
			}
		}
		return false
	}
	switch {
	case len(w) <= 3 || !has("s") || has("ss", "us", "is"):
		return w
	case len(w) > 4 && has("ies"):
		return w[:len(w)-3] + "y"
	case has("oes", "ches", "shes", "xes", "sses"):
		return w[:len(w)-2]
	}
	return w[:len(w)-1]
}

// Bought by the piece, but not said in the plural.
var uncounted = set("garlic", "celery", "broccoli", "cauliflower", "cabbage", "lettuce", "kale", "spinach", "chard", "corn",
	"cilantro", "parsley", "basil", "mint", "thyme", "rosemary", "dill", "sage", "oregano", "ginger", "asparagus", "fennel",
	"choy", "squash", "bread", "salmon", "fish", "cod", "tuna", "tilapia", "shrimp", "tofu", "tempeh", "cheese", "butter",
	"chicken", "beef", "pork", "bacon", "turkey", "rice", "pasta", "milk", "cream", "yogurt", "flour", "sugar",
	"broth", "stock", "sauce", "paste", "juice", "zest", "dough", "mix", "seasoning", "oil", "vinegar", "water", "wine")

// several is how a food's name is written for more than one: "Jalapeños, 2".
func several(name string) string {
	i := strings.LastIndexAny(name, " -") + 1
	last := strings.ToLower(name[i:])
	switch {
	case last == "" || strings.ContainsAny(name, ",()") || uncounted[last] || singular(last) != last || strings.HasSuffix(last, "s"):
		return name
	case last == "leaf" || last == "loaf" || last == "half":
		return name[:len(name)-1] + "ves"
	case last == "potato" || last == "tomato" || strings.HasSuffix(last, "ch") || strings.HasSuffix(last, "sh") || strings.HasSuffix(last, "x"):
		return name + "es"
	case strings.HasSuffix(last, "y") && len(last) > 2 && !strings.ContainsAny(last[len(last)-2:len(last)-1], "aeiou"):
		return name[:len(name)-1] + "ies"
	}
	return name + "s"
}
