package workload

import (
	"errors"
	"fmt"
	"math"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"google.golang.org/protobuf/types/known/structpb"

	"github.com/rshade/finfocus-spec/sdk/go/pluginsdk"
	pbc "github.com/rshade/finfocus-spec/sdk/go/proto/finfocus/v1"
)

const (
	// HoursPerMonth is the canonical month core and the other plugins use.
	HoursPerMonth = 730
	// MaxReasonLength is the decline-reason length core keeps in a note.
	MaxReasonLength = 160
	// ReasonWrongProvider declines a resource from another provider.
	ReasonWrongProvider = "kubernetes plugin prices only kubernetes:* resources"

	provider       = "kubernetes"
	liveClusterTip = "; for a live cluster use finfocus cost cluster"
)

type countRule int

const (
	countFromField countRule = iota
	countFromNodeHint
)

// kind describes where a workload type keeps its pod spec and pod count.
type kind struct {
	podSpec   string
	count     countRule
	countPath string
	usesHours bool
}

const templatePodSpec = "spec.template.spec"

// kindEntry pairs a priced workload type with how to read it and with the
// Terraform kubernetes provider's names for it, which Pulumi HCL records.
type kindEntry struct {
	resourceType   string
	terraformTypes []string
	kind           kind
}

// kindTable lists every workload type this plugin prices, in the order the
// decline reason names them. kindFor, TerraformTypes, and ReasonUnsupportedKind
// all read it, so adding a kind updates the message and the resolved types.
func kindTable() []kindEntry {
	replicated := kind{podSpec: templatePodSpec, countPath: "spec.replicas"}
	return []kindEntry{
		{
			resourceType:   "kubernetes:apps/v1:Deployment",
			terraformTypes: []string{"kubernetes_deployment", "kubernetes_deployment_v1"},
			kind:           replicated,
		},
		{
			resourceType:   "kubernetes:apps/v1:StatefulSet",
			terraformTypes: []string{"kubernetes_stateful_set", "kubernetes_stateful_set_v1"},
			kind:           replicated,
		},
		{
			resourceType:   "kubernetes:apps/v1:DaemonSet",
			terraformTypes: []string{"kubernetes_daemonset", "kubernetes_daemon_set_v1"},
			kind:           kind{podSpec: templatePodSpec, count: countFromNodeHint},
		},
		{
			resourceType:   "kubernetes:batch/v1:Job",
			terraformTypes: []string{"kubernetes_job", "kubernetes_job_v1"},
			kind:           kind{podSpec: templatePodSpec, countPath: "spec.parallelism", usesHours: true},
		},
		{
			resourceType:   "kubernetes:batch/v1:CronJob",
			terraformTypes: []string{"kubernetes_cron_job", "kubernetes_cron_job_v1"},
			kind: kind{
				podSpec:   "spec.jobTemplate.spec.template.spec",
				countPath: "spec.jobTemplate.spec.parallelism",
				usesHours: true,
			},
		},
	}
}

// TerraformTypes maps each Terraform name of a priced workload to its Pulumi
// type. Each call returns a new map.
func TerraformTypes() map[string]string {
	types := make(map[string]string)
	for _, entry := range kindTable() {
		for _, name := range entry.terraformTypes {
			types[name] = entry.resourceType
		}
	}
	return types
}

// kindFor returns how to read a workload type, and false for every type this
// plugin does not price.
func kindFor(resourceType string) (kind, bool) {
	for _, entry := range kindTable() {
		if entry.resourceType == resourceType {
			return entry.kind, true
		}
	}
	return kind{}, false
}

// ReasonUnsupportedKind declines a kubernetes type this plugin does not
// price, naming the kinds it does. The list comes from kindTable, so it
// cannot drift from kindFor.
func ReasonUnsupportedKind() string {
	entries := kindTable()
	names := make([]string, len(entries))
	for i, entry := range entries {
		names[i] = entry.resourceType[strings.LastIndex(entry.resourceType, ":")+1:]
	}
	return "kubernetes plugin prices " + joinAnd(names) + " only"
}

// joinAnd joins names with commas and an Oxford "and": "a, b, and c".
func joinAnd(names []string) string {
	switch len(names) {
	case 0:
		return ""
	case 1:
		return names[0]
	default:
		return strings.Join(names[:len(names)-1], ", ") + ", and " + names[len(names)-1]
	}
}

// Result is either a price (Reason empty) or a decline with an actionable
// Reason. Supports and GetProjectedCost share it so their answers agree.
type Result struct {
	PodHourly float64
	Hourly    float64 // Aggregate rate for all pods while the workload runs.
	Monthly   float64
	Hours     float64
	Note      string
	Reason    string
}

// Priced reports whether the workload was priced.
func (r Result) Priced() bool {
	return r.Reason == ""
}

type podCount struct {
	pods   int
	source string
}

// Estimate prices a declared workload as pods × per-pod hourly request cost ×
// hours, with rates and hints from cfg. It declines, in order: a resource from
// another provider; a kubernetes type it does not price; no attributes; the
// Terraform block layout; a Pulumi unknown count or quantity; an invalid count
// or quantity; no requests declared; a missing rate; a missing hint for the
// kind; then every invalid rate or hint the kind uses, in one reason.
func Estimate(desc *pbc.ResourceDescriptor, cfg Config) Result {
	if desc.GetProvider() != provider {
		return declined(ReasonWrongProvider)
	}
	k, ok := kindFor(desc.GetResourceType())
	if !ok {
		return declined(ReasonUnsupportedKind())
	}
	attrs := desc.GetAttributes()
	if attrs == nil {
		return declined("core sent no inputs for this workload; upgrade finfocus to price it")
	}

	if isTerraformLayout(attrs) {
		return declined(ReasonTerraformLayout)
	}

	count, countErr := readPodCount(attrs, k, cfg)
	requests, specErr := ReadPodSpec(attrs, k.podSpec)
	if err := firstReadError(countErr, specErr); err != nil {
		return declined(err.Error())
	}
	if !requests.CPUDeclared && !requests.MemoryDeclared {
		return declined("the workload declares no resource requests; set resource requests (cpu, memory) to price it")
	}
	if reason := settingsReason(k, cfg); reason != "" {
		return declined(reason)
	}

	hours := float64(HoursPerMonth)
	if k.usesHours {
		hours = cfg.JobHoursPerMonth.Value
	}
	podHourly := requests.CPUCores*cfg.CPUHourlyRate.Value + requests.MemoryGiB*cfg.MemoryGiBHourlyRate.Value
	hourly := float64(count.pods) * podHourly
	return Result{
		PodHourly: podHourly,
		Hourly:    hourly,
		Monthly:   hourly * hours,
		Hours:     hours,
		Note:      pricedNote(k, count, requests, cfg, podHourly, hours),
	}
}

// ReasonTerraformLayout declines a workload read from Terraform state or a
// Terraform plan.
const ReasonTerraformLayout = "the kubernetes plugin does not read Terraform's nested block layout yet; " +
	"it prices workloads from Pulumi programs, including Pulumi HCL"

// isTerraformLayout reports whether spec is a list. Terraform stores each
// nested block as a list, while a Pulumi program always records spec as an
// object, so reading on would report requests that are present as missing.
func isTerraformLayout(attrs *structpb.Struct) bool {
	_, isList := attrs.GetFields()["spec"].GetKind().(*structpb.Value_ListValue)
	return isList
}

func declined(reason string) Result {
	if utf8.RuneCountInString(reason) > MaxReasonLength {
		runes := []rune(reason)
		reason = string(runes[:MaxReasonLength-1]) + "…"
	}
	return Result{Reason: reason}
}

// firstReadError prefers an unknown value over an invalid one: an unknown
// explains the plan, while an invalid value may only be a preview artifact.
func firstReadError(errs ...error) error {
	for _, err := range errs {
		if _, ok := errors.AsType[*UnknownValueError](err); ok {
			return err
		}
	}
	return errors.Join(errs...)
}

func readPodCount(attrs *structpb.Struct, k kind, cfg Config) (podCount, error) {
	if k.count == countFromNodeHint {
		return podCount{pods: cfg.DaemonSetNodeCount.Value, source: "from " + EnvDaemonSetNodeCount}, nil
	}
	value, ok := pluginsdk.AttributeValue(attrs, k.countPath)
	if !ok || isNull(value) {
		return podCount{pods: 1, source: "default; " + k.countPath + " not set"}, nil
	}
	if isUnknown(value) {
		return podCount{}, &UnknownValueError{Path: k.countPath}
	}
	pods, ok := wholeCount(value)
	if !ok {
		return podCount{}, fmt.Errorf("%s=%s is not a whole number of pods", k.countPath, shortValue(value))
	}
	return podCount{pods: pods, source: k.countPath}, nil
}

func isNull(value *structpb.Value) bool {
	_, null := value.GetKind().(*structpb.Value_NullValue)
	return null
}

// maxCountBits limits a count to what an int32 holds, like the Kubernetes API.
const maxCountBits = 31

// wholeCount reads a pod count. The Terraform kubernetes provider declares
// replicas as a string, so a Pulumi HCL plan holds "2" rather than 2.
func wholeCount(value *structpb.Value) (int, bool) {
	switch v := value.GetKind().(type) {
	case *structpb.Value_NumberValue:
		n := v.NumberValue
		if !(n >= 0 && n <= math.MaxInt32 && n == math.Trunc(n)) {
			return 0, false
		}
		return int(n), true
	case *structpb.Value_StringValue:
		n, err := strconv.ParseUint(v.StringValue, 10, maxCountBits)
		return int(n), err == nil
	default:
		return 0, false
	}
}

func shortValue(value *structpb.Value) string {
	const maxLen = 24
	text := value.GetStringValue()
	if number, ok := value.GetKind().(*structpb.Value_NumberValue); ok {
		text = strconv.FormatFloat(number.NumberValue, 'f', -1, 64)
	}
	if utf8.RuneCountInString(text) > maxLen {
		text = string([]rune(text)[:maxLen]) + "…"
	}
	return strconv.Quote(text)
}

// settingsReason declines for an unset variable first, with the reason that
// says what to set, and otherwise names every invalid variable the kind uses
// at once so one run reports them all.
func settingsReason(k kind, cfg Config) string {
	if reason := missingRateReason(cfg); reason != "" {
		return reason
	}
	if reason := missingHintReason(k, cfg); reason != "" {
		return reason
	}
	return invalidReason(invalidSettings(k, cfg))
}

func missingRateReason(cfg Config) string {
	cpu, mem := cfg.CPUHourlyRate, cfg.MemoryGiBHourlyRate
	switch {
	case !cpu.Set && !mem.Set:
		return "no rate set: set " + EnvCPUHourlyRate + " and ..._MEMORY_GIB_HOURLY_RATE (USD)" + liveClusterTip
	case !cpu.Set:
		return "set " + EnvCPUHourlyRate + " (USD per vCPU-hour) to price workloads" + liveClusterTip
	case !mem.Set:
		return "set " + EnvMemoryGiBHourlyRate + " (USD per GiB-hour) to price workloads" + liveClusterTip
	default:
		return ""
	}
}

func missingHintReason(k kind, cfg Config) string {
	switch {
	case k.count == countFromNodeHint && !cfg.DaemonSetNodeCount.Set:
		return "set " + EnvDaemonSetNodeCount + " to the number of nodes to price a DaemonSet"
	case k.usesHours && !cfg.JobHoursPerMonth.Set:
		return "set " + EnvJobHoursPerMonth + " to the hours it runs each month to price a Job or CronJob"
	default:
		return ""
	}
}

// invalidSettings returns the rejected values the kind uses, in the order the
// variables are documented: both rates, then the kind's hint.
func invalidSettings(k kind, cfg Config) []error {
	errs := []error{cfg.CPUHourlyRate.Err, cfg.MemoryGiBHourlyRate.Err}
	if k.count == countFromNodeHint {
		errs = append(errs, cfg.DaemonSetNodeCount.Err)
	}
	if k.usesHours {
		errs = append(errs, cfg.JobHoursPerMonth.Err)
	}
	return slices.DeleteFunc(errs, func(err error) bool { return err == nil })
}

// invalidReason joins the rejected values with "; ", writing each later
// variable as "..._<rest>". When that does not fit in MaxReasonLength bytes
// (core truncates by bytes, so a multibyte value counts in full) it drops the
// values, and then the problems, so every variable stays named.
func invalidReason(errs []error) string {
	if len(errs) == 0 {
		return ""
	}
	for _, render := range []func(error) string{error.Error, withoutValue} {
		parts := make([]string, len(errs))
		for i, err := range errs {
			parts[i] = render(err)
			if i > 0 {
				parts[i] = abbreviated(parts[i])
			}
		}
		if reason := strings.Join(parts, "; "); len(reason) <= MaxReasonLength {
			return reason
		}
	}
	names := make([]string, len(errs))
	for i, err := range errs {
		names[i] = settingName(err)
		if i > 0 {
			names[i] = abbreviated(names[i])
		}
	}
	return "fix the invalid " + joinAnd(names)
}

func withoutValue(err error) string {
	if setting, ok := errors.AsType[*SettingError](err); ok {
		return setting.Name + " " + setting.Problem
	}
	return err.Error()
}

func settingName(err error) string {
	if setting, ok := errors.AsType[*SettingError](err); ok {
		return setting.Name
	}
	return err.Error()
}

func abbreviated(text string) string {
	if rest, ok := strings.CutPrefix(text, envPrefix); ok {
		return "..._" + rest
	}
	return text
}

func pricedNote(k kind, count podCount, requests PodRequests, cfg Config, podHourly, hours float64) string {
	var b strings.Builder
	fmt.Fprintf(&b, "Estimated from declared requests × configured rates: %s (%s) × $%s/pod-hour",
		pods(count.pods), count.source, number(podHourly))
	fmt.Fprintf(&b, " (%s vCPU × %s + %s GiB × %s)",
		number(requests.CPUCores), number(cfg.CPUHourlyRate.Value),
		number(requests.MemoryGiB), number(cfg.MemoryGiBHourlyRate.Value))
	fmt.Fprintf(&b, " × %s h", number(hours))
	if k.usesHours {
		b.WriteString(" (from " + EnvJobHoursPerMonth + ")")
	}
	if count.pods == 0 {
		b.WriteString(" (scaled to zero)")
	}
	if !requests.CPUDeclared {
		b.WriteString(" (cpu not declared, counted as 0)")
	}
	if !requests.MemoryDeclared {
		b.WriteString(" (memory not declared, counted as 0)")
	}
	if requests.UsedLimits {
		b.WriteString(" (limits used where requests are absent)")
	}
	b.WriteString(".")
	b.WriteString(" Rates from " + EnvCPUHourlyRate + " and " + EnvMemoryGiBHourlyRate +
		" are plugin configuration, not a real node price.")
	return b.String()
}

func pods(n int) string {
	if n == 1 {
		return "1 pod"
	}
	return strconv.Itoa(n) + " pods"
}

// number formats a value to at most six decimal places without trailing zeros.
func number(v float64) string {
	const scale = 1e6
	return strconv.FormatFloat(math.Round(v*scale)/scale, 'f', -1, 64)
}
