package payment

// allowed is the whole rulebook. Anything not listed here is rejected.
// Terminal states (succeeded, failed) have no outgoing edges.
var allowed = map[Status][]Status{
	Created: {Pending, Failed},
	Pending: {Succeeded, Failed, Unknown},
	Unknown: {Succeeded, Failed},
}

func CanTransition(from, to Status) bool {
	for _, s := range allowed[from] {
		if s == to {
			return true
		}
	}
	return false
}

func (s Status) IsTerminal() bool { return s == Succeeded || s == Failed }

func (s Status) Valid() bool {
	switch s {
	case Created, Pending, Unknown, Succeeded, Failed:
		return true
	}
	return false
}
