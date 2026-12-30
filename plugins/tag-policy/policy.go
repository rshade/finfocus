package tagpolicy

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"os"
	"regexp"
	"slices"
	"strings"

	"github.com/tailscale/hujson"
	"google.golang.org/protobuf/types/known/structpb"

	"github.com/rshade/finfocus-spec/sdk/go/pluginsdk"
	pbc "github.com/rshade/finfocus-spec/sdk/go/proto/finfocus/v1"
)

const maxPolicyBytes = 1 << 20

// Policy is the rule list loaded from a policy file. The zero value has no rules.
type Policy struct {
	rules []rule
}

type rule struct {
	id       string
	key      string
	severity pbc.PolicySeverity
	allowed  []string // nil means any non-empty value
	types    []*regexp.Regexp
}

type policyFile struct {
	Rules json.RawMessage `json:"rules"`
}

type policyRule struct {
	ID       string          `json:"id"`
	Key      string          `json:"key"`
	Severity string          `json:"severity"`
	Allowed  json.RawMessage `json:"allowed"`
	Types    []string        `json:"types"`
}

// unknownSentinel is the value Pulumi uses for a preview input that has not
// resolved. It is not a tag value.
const unknownSentinel = "04da6b54-80e4-46f7-96ec-b56ff0331ba9"

// Load reads a HuJSON policy file. The error names the file and, for a schema
// problem, the field. An empty path is rejected here; callers treat a blank
// setting as "no file" before they call Load.
func Load(path string) (Policy, error) {
	info, err := os.Stat(path)
	if err != nil {
		return Policy{}, fmt.Errorf("policy file %s: %w", path, err)
	}
	if info.Size() > maxPolicyBytes {
		return Policy{}, fmt.Errorf("policy file %s: size %d exceeds %d bytes", path, info.Size(), maxPolicyBytes)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return Policy{}, fmt.Errorf("policy file %s: %w", path, err)
	}
	standard, err := hujson.Standardize(data)
	if err != nil {
		return Policy{}, fmt.Errorf("policy file %s: %w", path, err)
	}
	if dupErr := duplicateTopKey(standard); dupErr != nil {
		return Policy{}, fmt.Errorf("policy file %s: %w", path, dupErr)
	}
	dec := json.NewDecoder(bytes.NewReader(standard))
	dec.DisallowUnknownFields()
	var file policyFile
	if err = dec.Decode(&file); err != nil {
		return Policy{}, fmt.Errorf("policy file %s: %w", path, err)
	}
	// More is false when the next byte is ] or }, so it misses a stray
	// delimiter. HuJSON already rejects those. This check still rejects any
	// bytes the decoder would skip.
	offset := dec.InputOffset()
	if offset < 0 || offset > int64(len(standard)) || len(bytes.TrimSpace(standard[offset:])) > 0 {
		return Policy{}, fmt.Errorf("policy file %s: extra content after the policy object", path)
	}
	rawRules, err := decodeRules(file.Rules)
	if err != nil {
		return Policy{}, fmt.Errorf("policy file %s: rules: %w", path, err)
	}
	rules := make([]rule, len(rawRules))
	seen := make(map[string]int, len(rawRules))
	for i, raw := range rawRules {
		parsed, parseErr := parseRule(path, i, raw)
		if parseErr != nil {
			return Policy{}, parseErr
		}
		if first, ok := seen[parsed.id]; ok {
			return Policy{}, fmt.Errorf(
				"policy file %s: rules[%d].id: %q repeats rules[%d].id",
				path,
				i,
				parsed.id,
				first,
			)
		}
		seen[parsed.id] = i
		rules[i] = parsed
	}
	return Policy{rules: rules}, nil
}

func parseRule(path string, i int, raw policyRule) (rule, error) {
	field := func(name, format string, args ...any) error {
		return fmt.Errorf("policy file %s: rules[%d].%s: "+format, append([]any{path, i, name}, args...)...)
	}
	if raw.ID == "" {
		return rule{}, field("id", "must not be empty")
	}
	if raw.Key == "" {
		return rule{}, field("key", "must not be empty")
	}
	severity, ok := severityValue(raw.Severity)
	if !ok {
		return rule{}, field("severity", "%q must be mandatory or advisory", raw.Severity)
	}
	allowed, err := parseAllowed(raw.Allowed)
	if err != nil {
		return rule{}, field("allowed", "%w", err)
	}
	if len(raw.Types) == 0 {
		return rule{}, field("types", "must list at least one type glob")
	}
	globs := make([]*regexp.Regexp, len(raw.Types))
	for j, pattern := range raw.Types {
		compiled, globErr := compileGlob(pattern)
		if globErr != nil {
			return rule{}, field("types", "types[%d]: %w", j, globErr)
		}
		globs[j] = compiled
	}
	return rule{id: raw.ID, key: raw.Key, severity: severity, allowed: allowed, types: globs}, nil
}

func parseAllowed(raw json.RawMessage) ([]string, error) {
	if len(raw) == 0 {
		return nil, nil
	}
	if bytes.Equal(raw, []byte("null")) {
		return nil, errors.New("must list at least one value, or be omitted")
	}
	var allowed []string
	if err := json.Unmarshal(raw, &allowed); err != nil {
		return nil, err
	}
	if len(allowed) == 0 {
		return nil, errors.New("must list at least one value, or be omitted")
	}
	return allowed, nil
}

// duplicateTopKey rejects a repeated key on the policy object. encoding/json
// keeps the last value, so a second "rules" would drop the rule list.
func duplicateTopKey(data []byte) error {
	dec := json.NewDecoder(bytes.NewReader(data))
	tok, err := dec.Token()
	if err != nil {
		return err
	}
	if tok != json.Delim('{') {
		return errors.New("policy must be an object")
	}
	seen := map[string]bool{}
	for dec.More() {
		keyTok, keyErr := dec.Token()
		if keyErr != nil {
			return keyErr
		}
		key, ok := keyTok.(string)
		if !ok {
			return errors.New("object key is not a string")
		}
		for existing := range seen {
			if strings.EqualFold(existing, key) {
				return fmt.Errorf("duplicate key %q", key)
			}
		}
		seen[key] = true
		var skip json.RawMessage
		if err = dec.Decode(&skip); err != nil {
			return err
		}
	}
	return nil
}

func decodeRules(raw json.RawMessage) ([]policyRule, error) {
	if len(raw) == 0 || bytes.Equal(raw, []byte("null")) {
		return nil, errors.New("must be an array")
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	tok, err := dec.Token()
	if err != nil {
		return nil, err
	}
	if tok != json.Delim('[') {
		return nil, errors.New("must be an array")
	}
	rules := []policyRule{}
	for dec.More() {
		var one json.RawMessage
		if err = dec.Decode(&one); err != nil {
			return nil, err
		}
		if err = duplicateTopKey(one); err != nil {
			return nil, err
		}
		ruleDec := json.NewDecoder(bytes.NewReader(one))
		ruleDec.DisallowUnknownFields()
		var rule policyRule
		if err = ruleDec.Decode(&rule); err != nil {
			return nil, err
		}
		rules = append(rules, rule)
	}
	return rules, nil
}

func severityValue(name string) (pbc.PolicySeverity, bool) {
	switch name {
	case "mandatory":
		return pbc.PolicySeverity_POLICY_SEVERITY_MANDATORY, true
	case "advisory":
		return pbc.PolicySeverity_POLICY_SEVERITY_ADVISORY, true
	default:
		return 0, false
	}
}

func compileGlob(pattern string) (*regexp.Regexp, error) {
	if pattern == "" {
		return nil, errors.New("pattern must not be empty")
	}
	var b strings.Builder
	b.WriteByte('^')
	for i := range len(pattern) {
		switch pattern[i] {
		case '*':
			b.WriteString(".*")
		case '?':
			b.WriteByte('.')
		default:
			b.WriteString(regexp.QuoteMeta(pattern[i : i+1]))
		}
	}
	b.WriteByte('$')
	return regexp.Compile(b.String())
}

func (r rule) matches(resourceType string) bool {
	for _, pattern := range r.types {
		if pattern.MatchString(resourceType) {
			return true
		}
	}
	return false
}

type tagValue struct {
	text     string
	isString bool
}

// evaluate answers every rule for one resource.
// A matching rule that cannot be read is an error result for the whole resource.
func (p Policy) evaluate(resource *pbc.ResourceDescriptor) *pbc.PolicyResult {
	outcomes := make([]*pbc.PolicyRuleOutcome, len(p.rules))
	var tags map[string]tagValue
	var readErr error
	read := false
	for i, item := range p.rules {
		if !item.matches(resource.GetResourceType()) {
			outcomes[i] = &pbc.PolicyRuleOutcome{
				RuleId:  item.id,
				Outcome: pbc.PolicyOutcome_POLICY_OUTCOME_NOT_APPLICABLE,
			}
			continue
		}
		if !read {
			tags, readErr = resourceTags(resource)
			read = true
		}
		if readErr != nil {
			return errorResult(readErr.Error())
		}
		if value, ok := tags[item.key]; ok && value.isString && value.text == unknownSentinel {
			return errorResult(item.key + " is unknown")
		}
		outcomes[i] = item.outcome(tags)
	}
	return &pbc.PolicyResult{
		Result: &pbc.PolicyResult_Evaluation{Evaluation: &pbc.PolicyEvaluation{Outcomes: outcomes}},
	}
}

func (r rule) outcome(tags map[string]tagValue) *pbc.PolicyRuleOutcome {
	result := &pbc.PolicyRuleOutcome{RuleId: r.id, Outcome: pbc.PolicyOutcome_POLICY_OUTCOME_PASS}
	value, found := tags[r.key]
	if !found {
		result.Outcome = pbc.PolicyOutcome_POLICY_OUTCOME_FAIL
		result.Severity = r.severity
		result.Message = "missing " + r.key
		if near := nearMisses(tags, r.key); len(near) > 0 {
			result.Message += "; found " + strings.Join(near, ", ")
		}
		return result
	}
	if !value.isString {
		return fail(r, r.key+" is not a string")
	}
	if value.text == "" {
		return fail(r, r.key+" is empty")
	}
	if r.allowed != nil && !slices.Contains(r.allowed, value.text) {
		return fail(r, fmt.Sprintf("%s is %q; allowed values are %s", r.key, value.text, strings.Join(r.allowed, ", ")))
	}
	return result
}

func fail(r rule, message string) *pbc.PolicyRuleOutcome {
	return &pbc.PolicyRuleOutcome{
		RuleId:   r.id,
		Outcome:  pbc.PolicyOutcome_POLICY_OUTCOME_FAIL,
		Severity: r.severity,
		Message:  message,
	}
}

func nearMisses(tags map[string]tagValue, key string) []string {
	var found []string
	for name := range tags {
		if name != key && strings.EqualFold(name, key) {
			found = append(found, name)
		}
	}
	slices.Sort(found)
	return found
}

func resourceTags(resource *pbc.ResourceDescriptor) (map[string]tagValue, error) {
	attrs := resource.GetAttributes()
	if attrs == nil {
		return nil, errors.New("attributes were not sent, so tags cannot be checked")
	}
	kind, ok := tagKind(resource.GetResourceType())
	if !ok {
		return nil, fmt.Errorf("no tag field is defined for type %q", resource.GetResourceType())
	}
	switch kind {
	case kindAWS:
		return awsTags(attrs)
	case kindLabels:
		return objectTags(attrs, "labels")
	case kindKubernetes:
		return objectTags(attrs, "metadata.labels")
	default:
		return objectTags(attrs, "tags")
	}
}

const (
	kindAWS = iota
	kindTags
	kindLabels
	kindKubernetes
)

func tagKind(resourceType string) (int, bool) {
	pkg, _, _ := strings.Cut(resourceType, ":")
	switch pkg {
	case "aws", "aws-native":
		return kindAWS, true
	case "azure", "azure-native", "azurerm":
		return kindTags, true
	case "gcp", "google", "google-native":
		return kindLabels, true
	case "kubernetes":
		return kindKubernetes, true
	default:
		return 0, false
	}
}

// awsTags lays the resource's own tags over tagsAll, so a key that exists only
// through the provider's default tags still counts, and the resource wins a conflict.
func awsTags(attrs *structpb.Struct) (map[string]tagValue, error) {
	base, err := objectTags(attrs, "tagsAll")
	if err != nil {
		return nil, err
	}
	over, err := objectTags(attrs, "tags")
	if err != nil {
		return nil, err
	}
	merged := make(map[string]tagValue, len(base)+len(over))
	maps.Copy(merged, base)
	maps.Copy(merged, over)
	return merged, nil
}

// objectTags reads tags at path. A missing or null value is an empty map.
// An object is a string map. A list is the {key, value} form some AWS
// resources use, including an empty list. Any other shape is an error, so
// the resource is not passed or failed on tags the plugin cannot read.
func objectTags(attrs *structpb.Struct, path string) (map[string]tagValue, error) {
	if parent, _, ok := strings.Cut(path, "."); ok {
		parentValue, parentFound := pluginsdk.AttributeValue(attrs, parent)
		if parentFound && !isNull(parentValue) && parentValue.GetStructValue() == nil {
			return nil, fmt.Errorf("%s is not an object", parent)
		}
	}
	value, found := pluginsdk.AttributeValue(attrs, path)
	if !found || isNull(value) {
		return map[string]tagValue{}, nil
	}
	if object := value.GetStructValue(); object != nil {
		return tagsFromObject(object), nil
	}
	if list := value.GetListValue(); list != nil {
		return tagsFromList(path, list)
	}
	return nil, fmt.Errorf("%s is not an object", path)
}

func tagsFromObject(object *structpb.Struct) map[string]tagValue {
	tags := make(map[string]tagValue, len(object.GetFields()))
	for key, item := range object.GetFields() {
		tags[key] = stringTag(item)
	}
	return tags
}

func tagsFromList(path string, list *structpb.ListValue) (map[string]tagValue, error) {
	tags := make(map[string]tagValue, len(list.GetValues()))
	for i, item := range list.GetValues() {
		object := item.GetStructValue()
		if object == nil {
			return nil, fmt.Errorf("%s[%d] is not an object", path, i)
		}
		keyValue, ok := object.GetFields()["key"]
		if !ok {
			return nil, fmt.Errorf("%s[%d] has no key", path, i)
		}
		if _, isString := keyValue.GetKind().(*structpb.Value_StringValue); !isString {
			return nil, fmt.Errorf("%s[%d].key is not a string", path, i)
		}
		key := keyValue.GetStringValue()
		if key == "" {
			return nil, fmt.Errorf("%s[%d].key is empty", path, i)
		}
		tags[key] = stringTag(object.GetFields()["value"])
	}
	return tags, nil
}

func stringTag(item *structpb.Value) tagValue {
	if item == nil {
		return tagValue{}
	}
	if _, ok := item.GetKind().(*structpb.Value_StringValue); ok {
		return tagValue{text: item.GetStringValue(), isString: true}
	}
	return tagValue{}
}

func isNull(value *structpb.Value) bool {
	_, ok := value.GetKind().(*structpb.Value_NullValue)
	return ok
}
