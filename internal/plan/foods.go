package plan

import (
	"regexp"
	"slices"
	"strings"
)

// Foods that people name with one word, such as "milk" for butter and cheese
// too. Everything goes by the names of ingredients, so it can miss something:
// nothing here may be used to say that a recipe is safe for an allergy.

type group struct {
	name  string         // as answers say it
	said  []string       // what people write for it
	about string         // for the settings page and the model
	has   *regexp.Regexp // foods that have it
	maybe *regexp.Regexp // foods that often do: they count for an allergy
	not   *regexp.Regexp // these have a word of has in their name, and none of it
	free  *regexp.Regexp // "gluten-free", "vegan": what is called that has none
	of    []*group       // made up of these instead
}

const (
	cheeseWords = `cheese|cheddar|parmesan|parmigiano|parmigiano[- ]reggiano|reggiano|pecorino|romano|asiago|mozzarella|burrata|bocconcini|feta|ricotta|mascarpone|halloumi|paneer|queso|cotija|gouda|gruyere|emmental|emmentaler|comte|brie|camembert|provolone|havarti|manchego|monterey jack|pepper jack|colby|muenster|gorgonzola|stilton|roquefort|fontina|quark|velveeta`
	pastaWords  = `pasta|spaghetti|penne|linguine|fettuccine|fettucine|macaroni|rigatoni|orzo|lasagna|lasagne|tortellini|ravioli|tagliatelle|pappardelle|farfalle|fusilli|rotini|bucatini|ziti|cavatappi|ditalini|vermicelli|angel hair|orecchiette|cannelloni|manicotti|gnocchi`
	animalFree  = `vegan|vegetarian|veggie|plant[- ]based|meatless|meat[- ]free`
	// Milk, cream and the like that come from plants.
	plants = `coconut|almond|oat|soy|soya|cashew|rice|hemp|pea|hazelnut|macadamia|pistachio|walnut|flax|sesame|sunflower(?: seed)?|seed|nut|peanut|pecan|cookie|apple|pumpkin|cocoa|cacao|shea`
	// What is made without wheat when it says what it's made of.
	otherFlour = `rice|corn|almond|coconut|chickpea|garbanzo|garbanzo bean|gram|besan|tapioca|potato|cassava|buckwheat|oat|sorghum|millet|quinoa|lentil|teff|masa|arrowroot|soy|soya|bean|amaranth|hazelnut|peanut|banana|plantain|nut|tigernut`
)

func free(s string) *regexp.Regexp { return regexp.MustCompile(`\b(?:` + s + `)\b`) }

var (
	cheeseFoods = &group{name: "cheese", said: []string{"cheese"}, about: "any cheese, such as parmesan and feta",
		has: words(cheeseWords), not: words(`romano (?:bean|pepper)|bean curd cheese`), free: free(`vegan|plant[- ]based|dairy[- ]free|cheese[- ]free`)}
	pastaFoods = &group{name: "pasta", said: []string{"pasta", "noodle"}, about: "pasta and noodles in any shape", has: words(pastaWords + `|noodle|ramen|udon|soba|somen`), free: free(`pasta[- ]free`)}

	milkFoods = &group{name: "milk", said: []string{"milk", "dairy", "lactose", "casein", "whey", "dairy product", "milk product", "cow milk", "cow's milk"},
		about: "any dairy, such as butter, cheese, cream and yogurt",
		has:   words(cheeseWords + `|milk|buttermilk|butter|ghee|cream|half[- ]and[- ]half|creme fraiche|creme|yogurt|yoghurt|kefir|curd|skyr|labneh|whey|casein|caseinate|custard|gelato|dulce de leche|alfredo|bechamel|hollandaise|bearnaise|tzatziki|raita|lassi|ranch|pesto|butterscotch|crema`),
		maybe: words(`margarine|chocolate|caramel|toffee|brioche|croissant|puff pastry|naan|creamer|nougat|nutella|mashed potato|pancake mix|biscuit mix|caesar dressing|cornbread`),
		// "coconut milk yogurt", but not "coconut milk chocolate"
		not:  words(`(?:` + plants + `)(?:[- ]based)?(?: milk)? (?:milk|cream|creamer|yogurt|yoghurt|butter|kefir)|butter ?nut|butter (?:lettuce|bean)|cream of (?:tartar|coconut|wheat|rice)|cream soda|bean curd|romano (?:bean|pepper)|butter-sized`),
		free: free(`vegan|plant[- ]based|(?:dairy|milk)[- ]free`)}

	glutenFoods = &group{name: "wheat or gluten", said: []string{"gluten", "wheat", "celiac", "coeliac", "wheat gluten"},
		about: "anything with wheat, barley or rye, such as flour, bread, pasta and soy sauce",
		has: words(pastaWords + `|wheat|wheatberry|wheatberries|flour|bread|breadcrumb|panko|couscous|noodle|ramen|udon|soba|somen|tortilla|bun|hoagie|dinner roll|crescent roll|pita|naan|baguette|ciabatta|focaccia|brioche|bagel|english muffin|croissant|crouton|toast|texas toast|cracker|pretzel|bulgur|farro|barley|rye|spelt|semolina|durum|kamut|freekeh|triticale|seitan|malt|beer|soy sauce|shoyu|teriyaki|hoisin|ponzu|pie ?crust|pastry|phyllo|filo|dough|pizza crust|biscuit|cake mix|pancake mix|` +
			`wonton|dumpling|gyoza|potsticker|egg roll wrapper|roux|stuffing|matzo|matzah|tempura|flatbread|crepe`),
		maybe: words(`oat|oatmeal|granola|muesli|cereal|tamari|miso|gravy|bouillon|meatball|imitation crab|surimi|cornbread|falafel|worcestershire|oyster sauce|gochujang|veggie burger|licorice|taco seasoning|taco shell|sausage`),
		not: words(`(?:` + otherFlour + `)(?: \w+)? flour|(?:rice|glass|mung bean|bean thread|cellophane|kelp|shirataki|konjac|zucchini|sweet potato(?: starch)?|corn|tofu) (?:stick )?(?:noodle|vermicelli|ramen)|` +
			`(?:rice|corn|chickpea|(?:red |green )?lentil|black bean|edamame|quinoa) (?:` + pastaWords + `)|(?:corn|cassava|almond flour|coconut flour|chickpea flour) tortilla|(?:rice|nut|seed|almond) cracker|(?:rice|corn) couscous|cauliflower couscous|tortilla chip|(?:root|ginger) beer`),
		free: free(`(?:gluten|wheat)[- ]free|flourless`)}

	eggFoods = &group{name: "egg", said: []string{"egg", "egg white", "egg yolk"}, about: "eggs, and what is made with them, such as mayonnaise and aioli",
		has:   words(`egg|yolk|mayonnaise|mayo|aioli|meringue|custard|hollandaise|bearnaise|brioche|challah|eggnog|quiche|frittata|omelette|omelet|tartar sauce|remoulade|carbonara|french toast|zabaglione|caesar dressing|ladyfinger`),
		maybe: words(`fresh pasta|ranch|meatball|imitation crab|surimi|marshmallow|pancake mix|gnocchi|veggie burger|nougat|coleslaw|ice cream|crepe`),
		not:   words(`egg ?plant|egg replacer|egg-sized`), free: free(`vegan|plant[- ]based|egg[- ]free|eggless`)}

	peanutFoods = &group{name: "peanuts", said: []string{"peanut", "groundnut"}, about: "peanuts, and what is made with them, such as peanut butter and satay",
		has: words(`peanut|groundnut|satay|pb2`), maybe: words(`mixed nut|trail mix|granola|mole|kung pao|chili crisp|pad thai sauce|nougat`), free: free(`(?:pea)?nut[- ]free`)}
	treeNutFoods = &group{name: "tree nuts", said: []string{"tree nut", "treenut"}, about: "almonds, walnuts, cashews and other tree nuts, and what is made with them, such as pesto; not peanuts or coconut",
		has:   words(`nut|walnut|hazelnut|filbert|almond|pecan|cashew|pistachio|macadamia|chestnut|pignoli|praline|marzipan|frangipane|nougat|nutella|gianduja|amaretti|pesto|romesco|dukkah|baklava`),
		maybe: words(`granola|muesli|trail mix|chocolate|mole|korma|biscotti|mortadella`),
		not:   words(`water chestnut|chestnut mushroom|corn nut|soy nut|tiger nut|grape nut|dough nut|coco nut`), free: free(`nut[- ]free`)}
	nutFoods = &group{name: "nuts", said: []string{"nut"}, about: "peanuts and tree nuts, and what is made with them, such as pesto; not coconut", of: []*group{peanutFoods, treeNutFoods}}

	soyGroup = &group{name: "soy", said: []string{"soy", "soya", "soybean", "soy bean"}, about: "soy sauce, tofu, edamame, miso and other soy",
		has:   words(`soy|soya|soybean|tofu|bean curd|tempeh|edamame|miso|natto|tamari|shoyu|teriyaki|hoisin|ponzu|yuba|tvp|textured vegetable protein|doubanjiang|gochujang|liquid amino`),
		maybe: words(`worcestershire|mayonnaise|mayo|margarine|chocolate|bouillon|veggie burger|oyster sauce|black bean sauce|imitation crab|surimi|vegan \w+|vegetarian \w+`),
		free:  free(`soya?[- ]free`)}
	sesameFoods = &group{name: "sesame", said: []string{"sesame", "sesame seed"}, about: "sesame, tahini, hummus and halva",
		has:   words(`sesame|tahini|hummus|halva|halvah|gomasio|za'?atar|dukkah|furikake|everything bagel|baba ganoush|baba ghanoush`),
		maybe: words(`bun|bagel|falafel|chili crisp|breadcrumb|cracker|teriyaki`), free: free(`sesame[- ]free`)}
	shellfishFoods = &group{name: "shellfish", said: []string{"shellfish", "crustacean", "mollusk", "mollusc"}, about: "shrimp, crab, clams, squid and other shellfish, and oyster sauce; not fish",
		has:   words(`shellfish|seafood|shrimp|prawn|crab|crabmeat|scallop|mussel|clam|clamato|lobster|crawfish|crayfish|langoustine|scampi|oyster|squid|calamari|octopus|cuttlefish|krill|cockle|abalone|conch|xo sauce|belacan`),
		maybe: words(`curry paste|kimchi|surimi|bouillabaisse|gumbo|paella|sambal`),
		not:   words(`(?:king )?oyster (?:mushroom|cracker)|crab ?apple|lobster mushroom`), free: free(animalFree + `|shellfish[- ]free`)}
	fishFoods = &group{name: "fish", said: []string{"fish"}, about: "any fish, such as salmon and cod, and what is made with it, such as fish sauce; not shellfish",
		has: words(`fish|seafood|salmon|trout|sardine|mackerel|herring|anchovy|anchovies|arctic char|cod|tilapia|halibut|tuna|ahi|snapper|haddock|bass|mahi|sole|catfish|swordfish|pollock|pollack|monkfish|flounder|turbot|perch|pike|walleye|grouper|barramundi|branzino|eel|unagi|lox|gravlax|kipper|caviar|roe|tobiko|` +
			`sturgeon|carp|rockfish|whitefish|whiting|hake|fishcake|surimi|imitation crab|bonito|dashi|nam pla|nuoc mam|worcestershire|caesar dressing`),
		maybe: words(`kimchi|curry paste|tapenade|puttanesca|bouillabaisse|paella`),
		not:   words(`goldfish cracker|swedish fish`), free: free(animalFree + `|fish[- ]free`)}
	seafoodFoods = &group{name: "seafood", said: []string{"seafood"}, about: "fish and shellfish, and what is made with them, such as fish sauce", of: []*group{fishFoods, shellfishFoods}}

	otherBird = `turkey|chicken|duck|beef|lamb|veal|tofu|tempeh|coconut|mushroom|seitan|soy|salmon|tuna`
	porkFoods = &group{name: "pork", said: []string{"pork", "pig"}, about: "pork, ham, bacon and sausage; not what is made of turkey or beef",
		has:   words(`pork|bacon|ham|hock|prosciutto|pancetta|guanciale|chorizo|salami|pepperoni|sausage|bratwurst|kielbasa|andouille|mortadella|bologna|hot dog|lard|lardon|speck|soppressata|nduja|capicola|coppa|spam|carnitas|chicharron|spare ?rib|baby back rib|tonkotsu|char siu|jamon|deli meat`),
		maybe: words(`gelatin|meatball|ground meat|refried bean|baked bean|gravy|marshmallow`),
		not:   words(`(?:` + otherBird + `)(?: \w+)? (?:bacon|sausage|ham|hot dog|pepperoni|salami|chorizo|bratwurst|kielbasa|bologna|andouille|deli meat|hock)|hot dog bun`), free: free(animalFree + `|pork[- ]free`)}
	beefFoods = &group{name: "beef", said: []string{"beef"}, about: "beef and veal, and broth made from it",
		has:   words(`beef|hamburger|steak|brisket|veal|sirloin|chuck|short rib|oxtail|rib ?eye|flank|tallow|suet|pastrami|bresaola`),
		maybe: words(`meatball|ground meat|gelatin|hot dog|bouillon|gravy|marshmallow`),
		not:   words(`(?:cauliflower|cabbage|tuna|salmon|swordfish|halibut|ham|pork|mushroom|lamb|turkey) steak|hamburger bun|steak (?:seasoning|sauce|spice)|pork flank`), free: free(animalFree + `|beef[- ]free`)}
	birdFoods = &group{name: "poultry", said: []string{"poultry", "bird"}, about: "chicken, turkey, duck and other birds, and broth made from them",
		has: words(`chicken|turkey|duck|goose|hen|quail|poultry|schmaltz`), not: words(`duck sauce|chicken of the woods`), free: free(animalFree)}
	gameFoods    = &group{name: "lamb and game", has: words(`lamb|mutton|goat|bison|venison|rabbit|liver|meat|meatball|gelatin|aspic`), not: words(`goat(?:'?s)? (?:cheese|milk|yogurt|yoghurt|butter)|coconut meat|(?:crab|lobster|clam) meat|meat (?:thermometer|tenderizer)`), free: free(animalFree)}
	redMeatFoods = &group{name: "red meat", said: []string{"red meat"}, about: "beef, pork, lamb and what is made of them, such as sausage", of: []*group{beefFoods, porkFoods, gameFoods}}
	// What a vegetarian leaves besides fish.
	landMeat  = &group{name: "meat", of: []*group{beefFoods, porkFoods, birdFoods, gameFoods}}
	meatFoods = &group{name: "meat or fish", said: []string{"meat", "meat or fish", "meat and fish"}, about: "meat, poultry, fish and shellfish, and broth and gelatin made from them. For meat without fish, write red meat, poultry",
		of: []*group{landMeat, fishFoods, shellfishFoods}}

	mushroomFoods = &group{name: "mushrooms", said: []string{"mushroom"}, about: "any mushroom, such as portobello and shiitake",
		has: words(`mushroom|cremini|crimini|portobello|portabella|shiitake|porcini|chanterelle|enoki|maitake|morel|chicken of the woods`), free: free(`mushroom[- ]free`)}
	berryFoods = &group{name: "berries", said: []string{"berry"}, about: "strawberries, blueberries and other berries",
		has: words(`berry|berries|strawberry|strawberries|blueberry|blueberries|raspberry|raspberries|blackberry|blackberries|cranberry|cranberries`)}
	alcoholFoods = &group{name: "alcohol", said: []string{"alcohol", "wine or beer"}, about: "wine, beer, spirits, and mirin and sake",
		has: words(`alcohol|wine|beer|vodka|rum|brandy|cognac|bourbon|whiskey|whisky|sherry|marsala|vermouth|tequila|sake|mirin|liqueur|champagne|prosecco|gin|kahlua`),
		not: words(`(?:wine|sherry|champagne|beer|malt) vinegar|(?:root|ginger) beer|rum extract`), free: free(`non-?alcoholic|alcohol[- ]free`)}
)

// allergens are the common causes of allergies, in the order they're said.
// asked: how a question names one.
var allergens = []struct {
	*group
	asked *regexp.Regexp
}{
	{glutenFoods, regexp.MustCompile(`\b(?:wheat|gluten|celiac|coeliac)\b`)},
	{milkFoods, regexp.MustCompile(`\b(?:dairy|milk|lactose|casein|whey|cheese|vegan)\b`)},
	{eggFoods, regexp.MustCompile(`\b(?:eggs?|vegan)\b`)},
	{peanutFoods, regexp.MustCompile(`\b(?:peanuts?|groundnuts?|nuts?)\b`)},
	{treeNutFoods, regexp.MustCompile(`\b(?:nuts?|almonds?|cashews?|walnuts?|pecans?|hazelnuts?|pistachios?)\b`)},
	{soyGroup, regexp.MustCompile(`\bsoy(?:a|beans?)?\b`)},
	{sesameFoods, regexp.MustCompile(`\bsesame\b`)},
	{shellfishFoods, regexp.MustCompile(`\b(?:shellfish|seafood|shrimps?|prawns?|crabs?|vegan|vegetarian)\b`)},
	{fishFoods, regexp.MustCompile(`\b(?:fish|seafood|vegan|vegetarian)\b`)},
	{landMeat, regexp.MustCompile(`\b(?:meat|vegan|vegetarian)\b`)},
}

var groups = []*group{milkFoods, cheeseFoods, glutenFoods, pastaFoods, eggFoods, peanutFoods, treeNutFoods, nutFoods, soyGroup, sesameFoods, shellfishFoods,
	fishFoods, seafoodFoods, porkFoods, beefFoods, birdFoods, redMeatFoods, meatFoods, mushroomFoods, berryFoods, alcoholFoods}

var groupSaid = func() map[string]*group {
	out := map[string]*group{}
	for _, g := range groups {
		for _, s := range g.said {
			out[foodWords(s)] = g
		}
	}
	return out
}()

var letters = strings.NewReplacer("è", "e", "é", "e", "ê", "e", "ë", "e", "à", "a", "â", "a", "ä", "a", "á", "a", "ã", "a", "î", "i", "ï", "i", "í", "i", "ì", "i",
	"ô", "o", "ö", "o", "ó", "o", "ò", "o", "ø", "o", "ù", "u", "û", "u", "ü", "u", "ú", "u", "ñ", "n", "ç", "c", "œ", "oe", "’", "'", "‘", "'", "‑", "-", "–", "-")

// spelled writes a name the way the lists do.
func spelled(s string) string {
	return letters.Replace(strings.Join(strings.Fields(strings.ToLower(s)), " "))
}

// find is the first word in a name that says it has this; "" = none. With
// careful, what often has it counts too.
func (g *group) find(name string, careful bool) string {
	for _, x := range g.of {
		if w := x.find(name, careful); w != "" {
			return w
		}
	}
	if g.has == nil {
		return ""
	}
	name = without(name, g.free)
	bare := name
	if g.not != nil {
		bare = g.not.ReplaceAllString(name, ",")
	}
	if w := g.has.FindString(bare); w != "" {
		return w
	}
	if careful && g.maybe != nil {
		return g.maybe.FindString(name)
	}
	return ""
}

var ends = map[string]bool{"and": true, "or": true, "with": true, "plus": true, "in": true, "for": true, "to": true, "if": true, "&": true}

// without takes out what a name calls free of something, and nothing else:
// "gluten-free flour, butter" and "flour (gluten-free)" both have no flour with
// gluten left, and "gluten-free bread or flour" does.
func without(name string, free *regexp.Regexp) string {
	if free == nil {
		return name
	}
	for range 5 {
		at := free.FindStringIndex(name)
		if at == nil {
			break
		}
		before, after := name[:at[0]], name[at[1]:]
		n, taken := 0, 0
		for n < len(after) && taken < 4 {
			w := strings.TrimLeft(after[n:], " ")
			gap := len(after[n:]) - len(w)
			end := strings.IndexAny(w, " ,;().")
			if end < 0 {
				end = len(w)
			}
			if end == 0 || ends[w[:end]] {
				break
			}
			n += gap + end
			taken++
		}
		if taken == 0 && strings.Trim(after, " ).") == "" { // it's said of what is before it
			before = strings.TrimRight(before, " ,(")
			cut := strings.LastIndexAny(before, ",;(") + 1
			ws := strings.Fields(before[cut:])
			keep := 0
			for i, w := range ws {
				if ends[w] {
					keep = i + 1
				}
			}
			before = before[:cut] + strings.Join(ws[:keep], " ")
		}
		name = before + ", " + after[n:]
	}
	return name
}

// Line is an ingredient, for looking at what is in it.
type Line struct {
	Food, Note string
	Recipe     string // the id of a recipe that is used as an ingredient
	Via        string // the recipe in the recipe that it comes from
}

// said is the food, and where it's from if that isn't the recipe itself.
func (l Line) said() string {
	if l.Via != "" {
		return l.Food + " (in the " + l.Via + ")"
	}
	return l.Food
}

const maxDepth = 4 // recipes in recipes in recipes

// Open puts what is in the recipes that a recipe uses with its own lines. get
// reads one, with its name. unread: those whose ingredients can't be seen.
func Open(lines []Line, get func(id string) (name string, lines []Line, ok bool)) (out []Line, unread []string) {
	var open func(lines []Line, via string, above []string)
	open = func(lines []Line, via string, above []string) {
		for _, l := range lines {
			if l.Via == "" {
				l.Via = via
			}
			out = append(out, l)
			if l.Recipe == "" {
				continue
			}
			name, sub, ok := "", []Line(nil), false
			if len(above) < maxDepth && !slices.Contains(above, l.Recipe) {
				name, sub, ok = get(l.Recipe)
			}
			name = firstOf(name, l.Food, "recipe in it")
			if !ok || len(sub) == 0 {
				if !slices.Contains(unread, name) {
					unread = append(unread, name)
				}
				continue
			}
			open(sub, name, append(slices.Clone(above), l.Recipe))
		}
	}
	open(lines, "", nil)
	return out, unread
}

// Brings lists the common allergens that changed lines have and the old ones
// don't, going by the names.
func Brings(old, changed []Line) []string {
	var out []string
	has := func(g *group, ls []Line) bool {
		return slices.ContainsFunc(ls, func(l Line) bool { return g.find(l.text(true), false) != "" })
	}
	for _, a := range allergens {
		if a.group != landMeat && has(a.group, changed) && !has(a.group, old) {
			out = append(out, a.name)
		}
	}
	return out
}

// text is what is looked at. A note is mostly about the cutting ("or tofu"),
// so it only counts in full where missing something is worse than a false
// alarm. That something is free of something always counts.
func (l Line) text(all bool) string {
	note := spelled(l.Note)
	if note == "" || !all && !saysFree.MatchString(note) {
		return spelled(l.Food)
	}
	return spelled(l.Food) + ", " + note
}

var saysFree = regexp.MustCompile(`\b(?:[a-z]+[- ]free|vegan|vegetarian|plant[- ]based|eggless)\b`)
