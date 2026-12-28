package grocery

// SameFood: are these two wordings of one purchase?
func SameFood(a, b string) bool { return canonical(a) == canonical(b) }

// Plain is a food's name without its cut, size and the like.
func Plain(food string) string { return canonical(food) }
