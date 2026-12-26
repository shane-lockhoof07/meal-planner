package grocery

import (
	"strings"
	"testing"

	"meal-planner/internal/mealie"
)

// Every line is one thing to buy, as recipes write it.
const oneThing = `green onion|green onions|scallion|spring onions|green onions (scallions)|scallions, sliced|bunch scallions|green onion tops
onion|yellow onion|onions|brown onion|medium yellow onion|cooking onion|yellow onions, diced|large onion, chopped
red onion|onion, red|small red onion|red onions, thinly sliced
garlic|garlic cloves|cloves garlic|minced garlic|garlic, minced|fresh garlic|garlic clove, minced|cloves of garlic|crushed garlic|chopped garlic
ginger|fresh ginger|ginger root|grated ginger|fresh ginger root|minced ginger|ginger, grated|gingerroot
cilantro|fresh cilantro|cilantro leaves|chopped cilantro|fresh cilantro leaves|chopped fresh cilantro|fresh coriander|cilantro, chopped
parsley|fresh parsley|italian parsley|flat-leaf parsley|chopped parsley|fresh italian parsley|curly parsley
bell pepper|bell peppers|sweet pepper|capsicum
red bell pepper|red pepper|red capsicum|red bell pepper, diced|red sweet pepper
green bell pepper|green pepper|green capsicum
tomato|tomatoes|fresh tomatoes|ripe tomato|vine tomato|tomatoes on the vine
cherry tomato|cherry tomatoes|cherry tomatoes, halved
grape tomato|grape tomatoes
diced tomatoes|canned diced tomatoes|diced tomato|can diced tomatoes|petite diced tomatoes|diced tomatoes, canned
crushed tomatoes|canned crushed tomatoes
chickpeas|garbanzo beans|canned chickpeas|garbanzos|chickpeas, drained and rinsed|chick peas|cooked chickpeas
black beans|canned black beans|black bean|black beans, drained and rinsed|cans black beans
kidney beans|red kidney beans|dark red kidney beans
cannellini beans|cannelini beans|cannellini|white kidney beans
chicken breast|chicken breasts|boneless skinless chicken breasts|boneless, skinless chicken breast|skinless, boneless chicken breast|chicken breast fillet|boneless skinless chicken breast halves|chicken breast, boneless
chicken thighs|boneless skinless chicken thighs|boneless, skinless chicken thighs|skinless boneless chicken thigh
ground beef|lean ground beef|extra lean ground beef|minced beef|beef mince|ground beef, lean|ground chuck
ground turkey|lean ground turkey|turkey mince|minced turkey
ground pork|minced pork|pork mince
salmon|salmon fillet|salmon fillets|skinless salmon fillets|salmon filets|skin-on salmon|wild salmon|salmon, skin on|center-cut salmon fillet|fresh salmon
cod|cod fillet|cod fillets|fresh cod|cod filets|skinless cod
shrimp|prawns|large shrimp|raw shrimp|peeled and deveined shrimp|shrimp, peeled and deveined|jumbo shrimp
parmesan|parmesan cheese|grated parmesan|parmigiano reggiano|freshly grated parmesan cheese|parmesan cheese, grated|shredded parmesan|parmigiano-reggiano cheese|parmesean cheese
cheddar|cheddar cheese|shredded cheddar cheese|cheddar cheese, shredded|shredded cheddar
sharp cheddar|sharp cheddar cheese
mozzarella|mozzarella cheese|shredded mozzarella|shredded mozzarella cheese
feta|feta cheese|crumbled feta|crumbled feta cheese|feta cheese, crumbled|feta crumbles
goat cheese|chevre|crumbled goat cheese
cream cheese|cream cheese, softened|softened cream cheese
butter|unsalted butter|salted butter|melted butter|butter, melted|softened butter|butter, softened|cold butter
greek yogurt|plain greek yogurt|greek yoghurt|full-fat greek yogurt
yogurt|plain yogurt|natural yogurt
heavy cream|heavy whipping cream|double cream|whipping cream
milk|whole milk
egg|eggs|large eggs|large egg|eggs, beaten|free-range eggs|beaten egg
chicken broth|chicken stock|low-sodium chicken broth|low sodium chicken stock|reduced-sodium chicken broth|unsalted chicken stock|chicken broth, low sodium
vegetable broth|vegetable stock|veggie broth|low-sodium vegetable broth|veggie stock
beef broth|beef stock|low-sodium beef broth
coconut milk|canned coconut milk|full-fat coconut milk|unsweetened coconut milk|full fat coconut milk
soy sauce|low-sodium soy sauce|reduced-sodium soy sauce|lite soy sauce|soya sauce
olive oil|extra virgin olive oil|extra-virgin olive oil|evoo
white rice|long-grain white rice|long grain rice|uncooked white rice
thai basil|thai basil leaves|fresh thai basil leaves
jasmine rice|white jasmine rice|steamed jasmine rice|uncooked jasmine rice|jasmine rice, uncooked|dry jasmine rice
brown rice|long-grain brown rice|uncooked brown rice
spaghetti|spaghetti noodles|spaghetti pasta|dried spaghetti
penne|penne pasta|penne rigate
quinoa|uncooked quinoa|dry quinoa|quinoa, rinsed
lentils|dried lentils|dry lentils
red lentils|dried red lentils|red lentil|split red lentils
potato|potatoes|medium potatoes
russet potato|russet potatoes|baking potatoes
yukon gold potatoes|yukon gold potato|gold potatoes|yellow potatoes|yukon potatoes
sweet potato|sweet potatoes|yam
zucchini|courgette|zucchinis|courgettes
eggplant|aubergine|aubergines|egg plant
spinach|fresh spinach|baby spinach|spinach leaves|fresh baby spinach|baby spinach leaves
frozen spinach|frozen chopped spinach
arugula|rocket|baby arugula|arugula leaves
kale|kale leaves|curly kale|chopped kale
romaine lettuce|romaine|romaine heart|hearts of romaine
broccoli|broccoli florets|broccoli head|fresh broccoli|broccoli crowns|broccoli, cut into florets|head broccoli
cauliflower|cauliflower florets|cauliflower head
mushrooms|fresh mushrooms|sliced mushrooms|white mushrooms|button mushrooms
cremini mushrooms|crimini mushrooms|baby bella mushrooms
green beans|string beans|fresh green beans|haricots verts
peas|frozen peas|green peas|petite peas
corn|corn kernels|sweet corn|sweetcorn
frozen corn|frozen corn kernels
carrot|carrots|large carrots|carrots, peeled|shredded carrots|grated carrot
celery|celery stalks|celery ribs|stalks celery|celery sticks|rib celery|ribs celery
cucumber|english cucumber|cucumbers|hothouse cucumber
avocado|avocados|ripe avocado|avocado, sliced|avocado slices
lemon|lemons|lemon juice|fresh lemon juice|juice of lemon|freshly squeezed lemon juice|lemon, juiced|lemon zest|zest of lemon|lemon wedges|lemon slices
lime|limes|lime juice|fresh lime juice|freshly squeezed lime juice|lime wedges|lime zest|juice of 1 lime|lime, juiced
orange|oranges|orange zest
jalapeño|jalapeno pepper|jalapeños|jalapeño peppers|jalapeno, seeded|jalapeno chile
serrano|serrano pepper|serrano chile|serrano chili pepper
corn tortillas|corn tortilla|small corn tortillas|yellow corn tortillas
flour tortillas|flour tortilla|large flour tortillas
basil|dried basil
fresh basil|basil leaves|fresh basil leaves|basil, fresh|fresh basil, chopped
fresh thyme|thyme sprigs|fresh thyme leaves|thyme, fresh|sprigs fresh thyme
fresh rosemary|rosemary sprigs|rosemary, fresh
fresh dill|dill, fresh|chopped fresh dill
mint|fresh mint|mint leaves|fresh mint leaves
chili powder|chilli powder|chile powder
smoked paprika|paprika, smoked
red pepper flakes|crushed red pepper|crushed red pepper flakes|chili flakes|red chili flakes|dried red pepper flakes
kosher salt|salt|sea salt|fine sea salt|table salt|coarse salt|coarse kosher salt
black pepper|ground black pepper|freshly ground black pepper|pepper|fresh cracked black pepper|cracked black pepper|freshly cracked black pepper
all-purpose flour|flour|plain flour|ap flour|all purpose flour|unbleached all-purpose flour
powdered sugar|confectioners sugar|confectioners' sugar|icing sugar
brown sugar|light brown sugar|packed brown sugar|dark brown sugar
sugar|white sugar|granulated sugar|caster sugar|cane sugar
cornstarch|corn starch|cornflour
baking soda|bicarbonate of soda|bicarb soda
panko|panko breadcrumbs|panko bread crumbs
breadcrumbs|bread crumbs|dry breadcrumbs|dried breadcrumbs
apple cider vinegar|cider vinegar
rice vinegar|rice wine vinegar|unseasoned rice vinegar
balsamic vinegar|balsamic
dijon mustard|dijon
mayonnaise|mayo
sesame oil|toasted sesame oil|dark sesame oil
tofu|firm tofu|extra firm tofu|extra-firm tofu|block tofu|tofu, extra firm
peanut butter|creamy peanut butter|smooth peanut butter
tomato paste|tomato purée paste|tomato paste, canned
honey|raw honey|runny honey
maple syrup|pure maple syrup
half and half|half-and-half|half & half
worcestershire sauce|worcestershire
sriracha|sriracha sauce
hot sauce|hot pepper sauce
ketchup|tomato ketchup|catsup
beets|beetroot|beet
bok choy|baby bok choy|pak choi
snow peas|mangetout|snow pea
shallot|eschalots|shallots|shallot, minced
bacon|bacon slices|thick-cut bacon|sliced bacon|bacon strips
italian sausage|italian sausages|mild italian sausage
flank steak|beef flank steak
beef chuck|chuck roast|beef chuck roast|boneless beef chuck
pork tenderloin|pork tenderloins`

// Every line is several things to buy that sound alike.
const manyThings = `onion|red onion|green onion|white onion
onion|onion powder
garlic|garlic powder
ginger|ground ginger
ginger|pickled ginger
coriander seeds|cilantro
ground coriander|cilantro
tomato|diced tomatoes|tomato paste|tomato sauce|sun-dried tomatoes|cherry tomatoes|crushed tomatoes
red bell pepper|roasted red peppers|red pepper flakes|green bell pepper
black pepper|bell pepper|cayenne pepper|white pepper
spinach|frozen spinach
corn|cornstarch|corn tortillas|baby corn|cornmeal
black beans|black bean sauce
green beans|kidney beans
chicken breast|chicken thighs|ground chicken|whole chicken|chicken sausage|rotisserie chicken|chicken broth
salmon|smoked salmon|canned salmon
milk|coconut milk|almond milk|buttermilk|evaporated milk|condensed milk|sweetened condensed milk
butter|peanut butter|almond butter
cream|sour cream|cream cheese|ice cream|cream of tartar
coconut milk|coconut cream|coconut water
rice|rice vinegar|rice noodles|brown rice|wild rice
jasmine rice|basmati rice
potato|sweet potato
yogurt|greek yogurt
egg|egg noodles|egg white|egg yolk
flour|whole wheat flour|almond flour|bread flour|flour tortillas
sugar|brown sugar|powdered sugar
vanilla extract|vanilla bean
olive oil|olives|sesame oil
lemon|lemongrass|lemon pepper
lime|lime leaves|key lime pie
green onion|onion powder
basil|thai basil|fresh basil
dried cranberries|cranberries|cranberry sauce
grapes|grape tomatoes
apple|apple cider vinegar|applesauce
mustard|dijon mustard|mustard seeds|dry mustard|mustard greens
baking powder|baking soda
beef broth|beef|ground beef
chili|chili powder|chili oil|chili sauce
soy sauce|soy milk
white wine|white wine vinegar|red wine
ground cumin|cumin seeds
celery|celery salt|celery seed
chickpeas|chickpea flour
tofu|silken tofu
paprika|smoked paprika
parmesan|parmesan rind
peas|split peas|black-eyed peas|snap peas|snow peas
cabbage|red cabbage|napa cabbage
curry powder|curry paste|red curry paste|green curry paste
kosher salt|celery salt|garlic salt
romaine lettuce|iceberg lettuce
tomato|canned tomatoes|diced tomatoes, canned
black beans|dried black beans
coconut milk|light coconut milk
milk|2% milk
greek yogurt|nonfat greek yogurt
almonds|sliced almonds|slivered almonds|almond milk
tuna|canned tuna
corn|canned corn|frozen corn
chicken breast|chicken, shredded|bone-in chicken breast
turkey|sliced turkey|ground turkey
coconut|shredded coconut|coconut milk
onion|dried minced onion|sweet onion
italian sausage|hot italian sausage
artichoke|canned artichoke
tortilla chips|corn tortillas
ribeye steak|strip steak
half and half|heavy cream`

func keyOf(t *testing.T, food string) string {
	t.Helper()
	items := map[string]*line{}
	add(items, week, meal(0, 1), ing(1, "cup", food, "", ""))
	for k := range items {
		return k
	}
	t.Fatalf("%q isn't an item", food)
	return ""
}

func TestOneThingIsOneItem(t *testing.T) {
	for _, group := range strings.Split(oneThing, "\n") {
		names := strings.Split(group, "|")
		for _, n := range names[1:] {
			if a, b := keyOf(t, names[0]), keyOf(t, n); a != b {
				t.Errorf("%q is %q, but %q is %q", names[0], a, n, b)
			}
		}
	}
}

func TestLookalikesStayApart(t *testing.T) {
	for _, group := range strings.Split(manyThings, "\n") {
		seen := map[string]string{}
		for _, n := range strings.Split(group, "|") {
			k := keyOf(t, n)
			if other, ok := seen[k]; ok {
				t.Errorf("%q and %q are both %q", other, n, k)
			}
			seen[k] = n
		}
	}
}

func TestMergedAmounts(t *testing.T) {
	for want, in := range map[string][]mealie.Ingredient{
		"Lemons, 2":           {ing(6, "tbsp", "lemon juice", "", ""), ing(1, "tsp", "lemon zest", "", ""), ing(1, "tbsp", "zest of 1 lemon", "", "")},
		"Limes, 3":            {ing(2, "", "juice of 1 lime", "", ""), ing(4, "", "lime wedges", "", "")},
		"Black beans, 3 cans": {ing(2, "", "cans black beans", "", ""), ing(1, "can", "black beans, drained and rinsed", "", "")},
		// The note says it's the fresh one, or the unit does.
		"Fresh basil, 3/4 cup":                           {ing(.5, "cup", "fresh basil", "", ""), ing(.25, "cup", "basil", "", "fresh, chopped")},
		"Fresh thyme, 5 sprigs | Check at home: 1 thing": {ing(3, "sprig", "thyme", "", ""), ing(2, "", "sprigs fresh thyme", "", ""), ing(1, "tsp", "thyme", "", "")},
	} {
		if got := titles(Build(week, []Meal{meal(0, 1, in...)})); got != want {
			t.Errorf("%q, want %q", got, want)
		}
	}
}

// A list from before a wording was known is found by the key it had, unless
// that is another item's.
func TestFormerKeys(t *testing.T) {
	got := Build(week, []Meal{meal(0, 1, ing(1, "tbsp", "minced ginger", "", ""), ing(1, "tbsp", "ginger", "", ""))})
	if len(got) != 1 || got[0].Key != "food:ginger" || !strings.Contains(strings.Join(got[0].Foods, " "), "food:minced ginger") {
		t.Errorf("%+v", got)
	}
	got = Build(week, []Meal{meal(0, 1, ing(3, "sprig", "thyme", "Produce", ""), ing(1, "cup", "thyme", "Produce", ""))})
	for _, it := range got {
		if len(got) != 2 || strings.Contains(strings.Join(it.Foods, " "), "food:thyme") {
			t.Errorf("%+v", got)
		}
	}
}
