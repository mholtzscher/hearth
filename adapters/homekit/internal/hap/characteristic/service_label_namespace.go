// Modified by Hearth; see HEARTH.md in the HAP source root.

package characteristic

// THIS FILE IS AUTO-GENERATED

const (
	ServiceLabelNamespaceDots           int = 0
	ServiceLabelNamespaceArabicNumerals int = 1
)

const TypeServiceLabelNamespace = "CD"

type ServiceLabelNamespace struct {
	*Int
}

func NewServiceLabelNamespace() *ServiceLabelNamespace {
	c := NewInt(TypeServiceLabelNamespace)
	c.Format = FormatUInt8
	c.Permissions = []string{PermissionRead}

	c.mustSetInitialValue(0)

	return &ServiceLabelNamespace{c}
}
