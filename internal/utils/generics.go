package utils

func Map[Input any, Output any](items []Input, transform func(Input) Output) []Output {
	results := make([]Output, len(items))
	for index, item := range items {
		results[index] = transform(item)
	}
	return results
}

func Filter[Item any](items []Item, keep func(Item) bool) []Item {
	results := make([]Item, 0, len(items))
	for _, item := range items {
		if keep(item) {
			results = append(results, item)
		}
	}
	return results
}

func Coalesce[Value comparable](values ...Value) Value {
	var zero Value
	for _, value := range values {
		if value != zero {
			return value
		}
	}
	return zero
}
