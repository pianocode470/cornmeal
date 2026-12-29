package grocery

import "strings"

// Words that place an item in a store section. They are checked in this
// order, so "canned tomato" is Pantry before "tomato" makes it Produce.
var sectionWords = []struct {
	section string
	words   []string
}{
	// A few names that would otherwise land in the wrong section.
	{"Spices & herbs", []string{"pepper flake", "chili flake", "chilli flake", "peppercorn",
		"fennel seed", "mustard seed", "celery seed", "ground mustard", "dry mustard", "mustard powder", "ground clo", // Key makes "cloves" into "clof"
		"garlic powder", "onion powder", "curry powder", "black pepper", "white pepper", "ground black", "ground white"}},
	{"Pantry", []string{"bouillon"}},
	{"Produce", []string{"bell pepper", "red pepper", "green pepper", "yellow pepper", "eggplant", "butternut",
		"green bean", "snap pea", "sugar snap", "fresh", "habanero", "scotch bonnet", "jalapeno", "serrano", "poblano"}},
	{"Pantry", []string{"canned", "can ", "crushed", "paste", "sauce", "stock", "broth", "dried", "flour", "sugar", "oil", "vinegar",
		"rice", "pasta", "spaghetti", "noodle", "macaroni", "penne", "oat", "bean", "lentil", "chickpea", "honey", "syrup", "baking",
		"yeast", "cocoa", "chocolate", "vanilla", "nut", "almond", "peanut", "walnut", "pecan", "cashew", "raisin", "salsa", "ketchup",
		"mustard", "mayonnaise", "mayo", "breadcrumb", "panko", "cornstarch", "tortilla chip", "coconut milk", "soy", "jam", "tahini",
		"bread crumb", "quinoa", "couscous", "wine", "molasses", "shortening", "extract", "olive", "caper", "pickle", "relish", "jelly",
		"preserves", "dressing", "juice"}},
	{"Spices & herbs", []string{"salt", "pepper", "cumin", "paprika", "cinnamon", "nutmeg", "oregano", "thyme", "rosemary", "basil",
		"parsley", "cilantro", "coriander", "dill", "mint", "chili powder", "chilli powder", "curry", "turmeric", "garam masala",
		"ginger", "clove", "bay leaf", "cardamom", "sage", "allspice", "cayenne", "seasoning", "spice"}},
	{"Meat & fish", []string{"chicken", "beef", "pork", "lamb", "turkey", "bacon", "sausage", "ham", "steak", "mince", "ground",
		"salmon", "tuna", "cod", "shrimp", "prawn", "fish", "anchov", "chorizo", "prosciutto", "duck", "veal", "meat"}},
	{"Dairy & eggs", []string{"milk", "cream", "butter", "cheese", "parmesan", "cheddar", "mozzarella", "feta", "ricotta", "yogurt",
		"yoghurt", "egg", "creme fraiche", "sour cream", "buttermilk", "ghee", "half and half", "half-and-half"}},
	{"Bakery", []string{"bread", "bun", "roll", "tortilla", "pita", "baguette", "bagel", "naan", "croissant", "wrap"}},
	{"Produce", []string{"onion", "garlic", "shallot", "scallion", "leek", "carrot", "celery", "potato", "tomato", "lettuce",
		"spinach", "kale", "cabbage", "broccoli", "cauliflower", "pepper", "zucchini", "courgette", "eggplant", "aubergine",
		"cucumber", "mushroom", "avocado", "lemon", "lime", "orange", "apple", "banana", "berr", "grape", "pear", "peach",
		"mango", "pineapple", "squash", "pumpkin", "corn", "pea", "green bean", "asparagus", "herb", "lettuce", "arugula",
		"rocket", "beet", "radish", "fennel", "jalapeno", "chili", "chilli", "fruit", "vegetable", "salad"}},
}

// Section guesses the store section from an item's key. Unknown items go
// to Other; a wrong guess only moves a line on the list.
func Section(key string) string {
	padded := " " + key + " "
	for _, s := range sectionWords {
		for _, w := range s.words {
			if strings.Contains(padded, " "+w) {
				return s.section
			}
		}
	}
	return "Other"
}
