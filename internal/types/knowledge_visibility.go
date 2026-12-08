package types

// KnowledgeVisibilityScope is either workspace-wide or restricted to one department.
type KnowledgeVisibilityScope string

const (
	KnowledgeVisibilityGeneral          KnowledgeVisibilityScope = "general"
	KnowledgeVisibilitySales            KnowledgeVisibilityScope = "sales"
	KnowledgeVisibilityEditorial        KnowledgeVisibilityScope = "editorial"
	KnowledgeVisibilitySecurityServices KnowledgeVisibilityScope = "security_services"
	KnowledgeVisibilityDevelopment      KnowledgeVisibilityScope = "development"
	KnowledgeVisibilityBoard            KnowledgeVisibilityScope = "board"
)

func (s KnowledgeVisibilityScope) IsValid() bool {
	return s == KnowledgeVisibilityGeneral || s.IsDepartment()
}

func (s KnowledgeVisibilityScope) IsDepartment() bool {
	switch s {
	case KnowledgeVisibilitySales, KnowledgeVisibilityEditorial, KnowledgeVisibilitySecurityServices,
		KnowledgeVisibilityDevelopment, KnowledgeVisibilityBoard:
		return true
	default:
		return false
	}
}
