package imsg

import "mayfly-go/pkg/i18n"

var En = map[i18n.MsgId]string{
	// tag
	LogTagSave:   "Tag Tree - Save",
	LogTagDelete: "Tag Tree - Delete",

	ErrNoAdminCreateTag:       "Non-administrators cannot add a root tag",
	ErrNoPermissionCreateTag:  "No permission to add the tag",
	ErrNoPermissionOpResource: "You do not have permission to manipulate this resource",
	ErrNoPermissionDeleteTag:  "You do not have permission to delete the tag",
	ErrConflictingCodePath:    "There are conflicting code paths",

	// team
	LogTeamSave:         "Team - Save",
	LogTeamDelete:       "Team - Delete",
	LogTeamAddMember:    "Team - Adding new members",
	LogTeamRemoveMember: "Team - Removing members",

	ErrNameExist:    "The team name already exists",
	ErrMemeberExist: "Member already exists",

	// ac
	LogAcShowPwd: "AC - View ciphertext",
	LogAcSave:    "AC - Save",
	LogAcDelete:  "AC - Delete",

	ErrPublicAcRelated:            "The public authorization credential has been associated",
	ErrResourceNoBindAc:           "Resources need to be bound to at least one authorization credential, which cannot be removed",
	ErrAcCodeExist:                "Authorization credential code [{{.acCode}}] already exists",
	ErrResourceTagNotExist:        "The resource tag [{{.resourceCode}}] does not exist. Check that the resource number is correct",
	ErrResourceNotExist:           "The resource information associated with the authorization credential does not exist, please check the resource code",
	ErrPublicAcNotAllowModifyType: "Public authorization credentials do not allow credential types to be modified",
	ErrPublicAcNotExist:           "Public authorization credentials [{{.acCode}}] do not exist",

	ErrTagNameEmpty:          "Tag/team name cannot be empty",
	ErrResourceTagProtected:  "Resource tag nodes are maintained by resource projection and cannot be modified or deleted from tag management",
	ErrNoPermissionUpdateTag: "No permission to modify the tag",
	ErrTagHasChildren:        "The tag has child nodes; delete the child nodes first",

	ErrLoginAccountNotFound:       "Login account information is not available in this context",
	ErrTagNotFound:                "Tag not found",
	ErrParentTagNotFound:          "Parent tag not found",
	ErrTagNameTooLong:             "Tag name length [{{.actual}}] exceeds limit [{{.max}}]",
	ErrTagRemarkTooLong:           "Tag remark length [{{.actual}}] exceeds limit [{{.max}}]",
	ErrTagCodePathTooLong:         "Tag codePath length [{{.actual}}] exceeds limit [{{.max}}]",
	ErrResourceTagParamNil:        "Save resource tag param cannot be nil",
	ErrResourceTagCodeEmpty:       "Resource code cannot be empty",
	ErrResourceTagTypeInvalid:     "Invalid resource type [{{.type}}]",
	ErrResourceTagParentNotExist:  "One or more resource groups do not exist",
	ErrResourceTagParentNotPlain:  "Resource group [{{.codePath}}] is not a normal tag",
	ErrRelateTagPathInvalid:       "There is an invalid tag path",
	ErrAuthCertRelateParamNil:     "RelateAuthCert param cannot be nil",
	ErrAuthCertResourceCodeEmpty:  "The resource code of the authorization credential cannot be empty",
	ErrAuthCertResourceTypeEmpty:  "The resource type of the authorization credential cannot be empty",
	ErrAuthCertNil:                "Authorization credential cannot be nil",
	ErrAuthCertNotFound:           "Authorization credential not found",
	ErrPublicAcBindPublic:         "Public authorization credentials are not allowed to bind other public authorization credentials",
	ErrPrivateAcToPublic:          "Non-public authorization credentials are not allowed to be modified to public credentials",
	ErrAuthCertCodeTooLong:        "The authorization credential code cannot exceed {{.max}} characters",
	ErrAuthCertCodeInvalid:        "The authorization credential code cannot contain '/' or '|'",
	ErrPublicAcRefCodeEmpty:       "The code of the referenced public authorization credential cannot be empty",
	ErrAuthCertCodeNotUnique:      "The authorization credential code [{{.acCode}}] is not unique",
	ErrAuthCertAccountNotExist:    "An authorization credential account does not exist for this resource",
	ErrOpLogTagNotFound:           "Tag resource not found",
	ErrTeamNotFound:               "Team not found",
	ErrAccountNotExist:            "Account does not exist",
	ErrAuthCertCodeEmpty:          "Authorization credential code cannot be empty",
	ErrAuthCertCiphertextRequired: "The ciphertext type was changed; please re-enter the ciphertext",

	ErrTeamValidityInvalid:           "Team validity start time must be earlier than end time",
	ErrResourceTagParentRequired:     "Resource must belong to at least one resource group",
	ErrConcurrentOperation:           "Operation is in progress, please try again later",
	ErrAuthCertTypeInvalid:           "Invalid authorization credential type",
	ErrAuthCertCiphertextTypeInvalid: "Invalid authorization credential ciphertext type",
}
