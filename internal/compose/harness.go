package compose

import (
	"fmt"
	"strconv"
	"strings"

	"go.yaml.in/yaml/v3"

	"github.com/d0lim/cockpit/internal/buildcache"
	"github.com/d0lim/cockpit/internal/contract"
)

const HarnessVersion = 8

const ProbeHostEntry = "host.docker.internal:host-gateway"

const (
	LabelManaged     = "io.cockpit.managed"
	LabelRunID       = "io.cockpit.run-id"
	LabelRole        = "io.cockpit.role"
	RoleEdge         = "cockpit-edge"
	RoleRunner       = "cockpit-runner"
	RoleProbe        = "cockpit-probe"
	RoleProbeControl = "cockpit-probe-control"
	RoleBuilder      = "builder"
	RoleOTLP         = "cockpit-otlp"
	RoleWire         = "cockpit-wire"
	ProfileRunner    = "runner"
	ProfileProbe     = "probe"
	DefaultNetwork   = "default"
	EgressNetwork    = "egress"
	runnerMemLimit   = "1g"
	runnerPidsLimit  = 512
	otlpPort         = "4318"
)

var HarnessServices = []string{RoleEdge, RoleRunner, RoleProbe, RoleProbeControl, RoleOTLP, RoleWire}

var OTLPEnvironment = map[string]string{
	"OTEL_EXPORTER_OTLP_ENDPOINT": "http://" + RoleOTLP + ":" + otlpPort,
	"OTEL_EXPORTER_OTLP_PROTOCOL": "http/protobuf",
	"OTEL_METRIC_EXPORT_INTERVAL": "2000",
	"OTEL_BSP_SCHEDULE_DELAY":     "500",
	"OTEL_TRACES_SAMPLER":         "parentbased_always_on",
}

func OTLPDeclared(d contract.Declaration) bool {
	return len(d.Telemetry.OTLP.Services) > 0
}

type HarnessInput struct {
	RunID       string
	RunnerImage string
	PortBase    int
	Layout      Layout
	Loaded      Loaded
	RunnerUser  string
	Wire        bool
	BuildCache  buildcache.Dir
}

type tagged struct {
	tag   string
	value any
}

func (t tagged) MarshalYAML() (any, error) {
	var n yaml.Node
	if err := n.Encode(t.value); err != nil {
		return nil, err
	}
	n.Tag = t.tag
	return &n, nil
}

type bind struct {
	Type     string `yaml:"type"`
	Source   string `yaml:"source"`
	Target   string `yaml:"target"`
	ReadOnly bool   `yaml:"read_only,omitempty"`
}

func labels(runID, role string) map[string]string {
	l := map[string]string{LabelManaged: "true", LabelRunID: runID}
	if role != "" {
		l[LabelRole] = role
	}
	return l
}

func hardened(svc map[string]any) map[string]any {
	svc["read_only"] = true
	svc["cap_drop"] = []string{"ALL"}
	svc["security_opt"] = []string{"no-new-privileges:true"}
	svc["pids_limit"] = runnerPidsLimit
	svc["mem_limit"] = runnerMemLimit
	return svc
}

func Harness(in HarnessInput) ([]byte, error) {
	if in.RunID == "" || in.RunnerImage == "" || in.PortBase <= 0 {
		return nil, fmt.Errorf("harness needs a run id, a runner image and a port base")
	}
	decl, model := in.Loaded.Declaration, in.Loaded.Model
	inner := []string{DefaultNetwork}
	projectNetwork := func() map[string]any {
		network := map[string]any{"labels": labels(in.RunID, "")}
		if decl.NetworkLevel() == contract.NetworkSealed {
			network["internal"] = true
		}
		return network
	}
	networks := map[string]any{
		DefaultNetwork: projectNetwork(),
		EgressNetwork:  map[string]any{"labels": labels(in.RunID, "")},
	}
	for _, name := range sortedKeys(model.Networks) {
		if model.Networks[name] || name == DefaultNetwork {
			continue
		}
		networks[name] = projectNetwork()
		inner = append(inner, name)
	}
	volumes := map[string]any{}
	for _, name := range sortedKeys(model.Volumes) {
		if !model.Volumes[name] {
			volumes[name] = map[string]any{"labels": labels(in.RunID, "")}
		}
	}
	services := map[string]any{}
	for _, name := range model.ServiceNames() {
		svc := map[string]any{"labels": labels(in.RunID, ""), "ports": tagged{"!reset", []string{}}}
		if name == decl.Project.Builder {
			svc["labels"] = labels(in.RunID, RoleBuilder)
			svc["networks"] = tagged{"!override", []string{EgressNetwork}}
			if in.RunnerUser != "" {
				svc["user"] = in.RunnerUser
			}
		}
		if from, to, ok := in.BuildCache.Refs(name); ok && model.Builds[name] {
			svc["build"] = map[string]any{"cache_from": tagged{"!override", []string{from}}, "cache_to": tagged{"!override", []string{to}}}
		}
		services[name] = svc
	}
	for _, name := range decl.Telemetry.OTLP.Services {
		svc, ok := services[name].(map[string]any)
		if !ok || name == decl.Project.Builder {
			return nil, fmt.Errorf("telemetry service %q is not a project service of the model", name)
		}
		svc["environment"] = OTLPEnvironment
	}
	image := func(role string) map[string]any {
		return map[string]any{"image": in.RunnerImage, "pull_policy": "never", "labels": labels(in.RunID, role)}
	}
	edge := hardened(image(RoleEdge))
	edge["command"] = append([]string{"edge"}, edgeRoutes(decl.Ports)...)
	edge["networks"] = append(append([]string{}, inner...), EgressNetwork)
	edge["ports"] = edgePublished(in.PortBase, decl.Ports)
	services[RoleEdge] = edge
	runner := hardened(image(RoleRunner))
	runner["profiles"] = []string{ProfileRunner}
	runner["networks"] = inner
	runner["tmpfs"] = []string{"/tmp"}
	runner["volumes"] = runnerBinds(in.Layout, decl.Inputs.RunnerSources)
	runnerEnv := map[string]string{"COCKPIT_RUNNER_IMAGE": in.RunnerImage, "E2E_EXEC_OUT": "${E2E_EXEC_OUT:-}", "COCKPIT_TRACE_ID": "${COCKPIT_TRACE_ID:-}"}
	inScripts := func(p contract.RelPath) string {
		return strings.ReplaceAll("/work/scripts/"+strings.TrimPrefix(string(p), string(decl.Scripts.Dir)+"/"), "$", "$$")
	}
	if decl.Scripts.Env != "" {
		runnerEnv["E2E_ENV"] = inScripts(decl.Scripts.Env)
	}
	if decl.Scripts.Suites != decl.Scripts.Dir+"/suites" {
		runnerEnv["COCKPIT_SUITES"] = inScripts(decl.Scripts.Suites)
	}
	runner["environment"] = runnerEnv
	if in.RunnerUser != "" {
		runner["user"] = in.RunnerUser
	}
	services[RoleRunner] = runner
	for role, nets := range map[string][]string{RoleProbe: {DefaultNetwork}, RoleProbeControl: {EgressNetwork}} {
		probe := hardened(image(role))
		probe["profiles"] = []string{ProfileProbe}
		probe["networks"] = nets
		probe["command"] = []string{"probe", strconv.Itoa(CanaryPort(in.PortBase))}
		probe["extra_hosts"] = []string{ProbeHostEntry}
		services[role] = probe
	}
	if OTLPDeclared(decl) {
		otlp := hardened(image(RoleOTLP))
		otlp["command"] = []string{"otlp", ":" + otlpPort}
		otlp["networks"] = inner
		services[RoleOTLP] = otlp
	}
	if in.Wire {
		if err := addWireRecorder(in, services, inner, hardened(image(RoleWire))); err != nil {
			return nil, err
		}
	}
	doc := map[string]any{"services": services, "networks": networks}
	if len(volumes) > 0 {
		doc["volumes"] = volumes
	}
	return yaml.Marshal(doc)
}

func runnerBinds(l Layout, sources []contract.RunnerSource) []bind {
	binds := []bind{
		{Type: "bind", Source: l.Work + "/scripts", Target: "/work/scripts", ReadOnly: true},
		{Type: "bind", Source: l.Work + "/" + DeclarationPath, Target: "/work/" + DeclarationPath, ReadOnly: true},
		{Type: "bind", Source: l.Work + "/e2e", Target: "/work/e2e"},
	}
	for _, s := range sources {
		binds = append(binds, bind{Type: "bind", Source: l.Work + "/source/" + string(s.Name), Target: "/work/source/" + string(s.Name), ReadOnly: true})
	}
	return binds
}
