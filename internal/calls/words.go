package calls

type LinkKind string

const (
	LinkExact      LinkKind = "exact"
	LinkTraced     LinkKind = "traced"
	LinkBackground LinkKind = "background"
	LinkTime       LinkKind = "time"
	LinkNone       LinkKind = "none"
)

type Naming string

const (
	NamedServed    Naming = "served"
	NamedAlias     Naming = "alias"
	NamedAddressed Naming = "addressed"
	NamedNone      Naming = "none"
)

type Rule uint8

const (
	RuleRunnerCall Rule = iota + 1
	RuleOtherService
	RuleOwnClient
	RuleLink
	RuleRunnerUnheld
	RuleUnknownCaller
	RuleRunnerLeaf
	RuleClientLeaf
)

const (
	NoStep        = -1
	RunnerCaller  = "cockpit-runner"
	harnessPrefix = "cockpit-"
	nameLimit     = 120
	execInfix     = "/exec/"
	w3cPrefix     = "w3c:"
	otlpCollector = "otlp"
	runnerSource  = "runner"
	stepPrefix    = "step:"
	callPrefix    = "call:"
)
