package calls

import "strconv"

func (r Record) Why(i int) string {
	c := r.Calls[i]
	step := r.stepName(c)
	switch c.Link {
	case LinkExact:
		return whyExact(c, step)
	case LinkTraced:
		text := "The span chain of this call leads to " + r.parentName(c) + "."
		if step != "" {
			text += " It is listed under step " + step + "."
		}
		return text
	case LinkBackground:
		text := "The span chain of this call starts at a root that no call started"
		if c.Root != "" {
			text += ": " + c.Root
		}
		text += "."
		if step != "" {
			text += " It ran while step " + step + " ran, and nothing ties it to the step."
		}
		return text
	case LinkTime:
		return "This call started while step " + step + " ran, and its span chain breaks at a span the stream does not hold."
	}
	return "This call started outside every step."
}

func whyExact(c Call, step string) string {
	if c.Rule == RuleRunnerUnheld {
		return "A request of the runner that the stream holds no record of started this span while step " + step + " ran."
	}
	text := "The runner sent this request"
	if step != "" {
		text += " for step " + step
	}
	if c.Carried != "" {
		text += ", and it carried span " + c.Carried
	}
	return text + "."
}

func (r Record) stepName(c Call) string {
	switch {
	case c.Exec.Name != "":
		return c.Exec.Flow + " › " + c.Exec.Step + " of exec " + c.Exec.Name
	case c.Step != NoStep:
		return r.Steps[c.Step].Flow + " › " + r.Steps[c.Step].Step
	}
	return ""
}

func (r Record) parentName(c Call) string {
	if c.Parent < 1 || int(c.Parent) > len(r.Calls) {
		return "another call"
	}
	p := r.Calls[c.Parent-1]
	return "call " + strconv.FormatInt(p.Seq, 10) + " (" + party(p.Caller, "an unknown caller") + " to " + party(p.Target, "an unnamed target") + ")"
}

func party(name, missing string) string {
	if name == "" {
		return missing
	}
	return name
}
