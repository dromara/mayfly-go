package imsg

import "mayfly-go/pkg/i18n"

var En = map[i18n.MsgId]string{
	// access
	ErrAccessDenied:               "The operation was denied by an access policy",
	ErrAuthorizationIndeterminate: "Unable to determine the authorization context; the operation was denied",

	LogPolicySave:         "Access Policy - Save",
	LogPolicyDelete:       "Access Policy - Delete",
	LogPolicyChangeStatus: "Access Policy - Change Status",

	ErrPolicyScopeTypeInvalid:       "Scope resource type {{.scopeType}} is not declared",
	ErrPolicyScopeRequired:          "Scope is required",
	ErrPolicyKindNotRegistered:      "Object kind {{.kind}} is not registered",
	ErrPolicyKindParentMismatch:     "Object kind {{.kind}} cannot be attached to resource type {{.scopeType}}",
	ErrPolicyPatternRequired:        "Object name pattern is required",
	ErrPolicyMatcherNotRegistered:   "Matcher {{.matcher}} is not registered",
	ErrPolicySubjectTypeRequired:    "Subject type is required",
	ErrPolicySubjectTypeUnsupported: "Subject type {{.subjectType}} is not supported: account/team/role/all are accepted",
	ErrPolicySubjectAllWithIds:      "The all subject does not accept an id list",
	ErrPolicySubjectEmpty:           "Subject is required: use the all subject for everyone, an empty set is not allowed",
	ErrPolicySubjectIdZero:          "Subject id cannot be 0",
	ErrPolicyActionNotAccepted:      "Object kind {{.kind}} does not accept action {{.action}}",
	ErrPolicyEffectInvalid:          "Effect {{.effect}} must be allow or deny",
	ErrPolicyVolatileAllow:          "Object kind {{.kind}} has volatile object names; allow policies are not allowed",
	ErrPolicyFilterUnsupported:      "Object kind {{.kind}} does not support row filters",
	ErrPolicyFilterRequired:         "Row filter is required for object kind {{.kind}}",
	ErrPolicyFilterDeny:             "Row filters are only allowed on allow policies: deny combined with a filter has no defined semantics",
	ErrPolicyQueryRequired:          "Query condition is required",
	ErrPolicyEmpty:                  "Policy cannot be empty",
	ErrPolicyNotFound:               "Policy not found",
	ErrPolicyIdRequired:             "Policy id is required",
	ErrExplainScopeRequired:         "Either scopeRef or scopePaths is required",
	ErrPolicyAdminOnly:              "Only the super administrator can configure access policies",
	ErrPolicyPatternInvalidRegex:    "Object name pattern is not a valid regular expression: {{.error}}",
	ErrPolicyGroupHeadLost:          "The policy scopes changed while saving (concurrent edit or the policy was deleted); refresh the list and retry",
	ErrPolicyPatternWildcard:        "Pattern {{.pattern}} uses * or ?, but the {{.matcher}} matcher treats them as literal characters, so this policy can never match any object: choose the glob or regex matcher, or remove the wildcards",
	ErrPolicyProbeListTooLarge:      "A pattern probe accepts at most {{.maxPatterns}} patterns and {{.maxNames}} object names (got {{.patterns}} / {{.names}})",
	ErrPolicyStatusInvalid:          "Status {{.status}} is not a known value, use 1 (enabled) or -1 (disabled)",
	ErrPolicyPatternUnknownField:    "Object name pattern contains field {{.field}} that the object kind does not support",
	ErrPolicyPatternFieldRequired:   "Object name pattern is missing required field {{.field}}",
	ErrPolicyGroupSharedRecord:      "This policy belongs to a rule attached to multiple scopes; edit it as a whole on the access policy page",
	ErrPolicyRuleTooLarge:           "A rule expands to at most {{.max}} records (scopes × patterns), got {{.actual}}; select fewer scopes or patterns",
}
