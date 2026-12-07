package notes

// OutsideTemplates is a SQL condition that is true for a note (idColumn, a column of the enclosing query) that is not
// the member's Templates note or anywhere below it (D4). It uses $1 as the owner and $2 as the workspace, as the Tasks
// and Decisions queries do, so those views never list a template's checklist or decision blocks as real ones.
func OutsideTemplates(idColumn string) string {
	return idColumn + ` NOT IN (WITH RECURSIVE tpl(id) AS (
		SELECT t.id FROM public.mindmax_notes t WHERE t.owner_id=$1 AND t.workspace_id=$2 AND t.is_templates AND t.deleted_at IS NULL
		UNION SELECT c.id FROM public.mindmax_notes c JOIN tpl ON c.parent_id=tpl.id WHERE c.owner_id=$1 AND c.workspace_id=$2) SELECT id FROM tpl)`
}
