package payment

import "testing"

func TestCanTransition(t *testing.T) {
	all := []Status{Created, Pending, Unknown, Succeeded, Failed}
	valid := map[[2]Status]bool{
		{Created, Pending}: true, {Created, Failed}: true,
		{Pending, Succeeded}: true, {Pending, Failed}: true, {Pending, Unknown}: true,
		{Unknown, Succeeded}: true, {Unknown, Failed}: true,
	}
	for _, from := range all {
		for _, to := range all {
			if got, want := CanTransition(from, to), valid[[2]Status{from, to}]; got != want {
				t.Errorf("CanTransition(%s,%s)=%v want %v", from, to, got, want)
			}
		}
	}
}

func TestTerminalStatesHaveNoExit(t *testing.T) {
	for _, s := range []Status{Succeeded, Failed} {
		if !s.IsTerminal() || len(allowed[s]) != 0 {
			t.Errorf("%s must be terminal with no outgoing transitions", s)
		}
	}
}
