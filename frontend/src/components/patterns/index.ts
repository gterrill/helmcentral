// ADR 0142: the CRUD pattern library's barrel. Every Equipment-style index
// or details page composes these instead of reaching for ui/table or
// ui/card directly - see docs/adr/0142-crud-pattern-library.md.
//
// The dev-only gallery (gallery.tsx) is deliberately NOT re-exported here:
// it exists to demonstrate these patterns with fixture data, not to be
// composed by one, and barrelling it in would pull its fixtures into every
// production bundle that imports anything from this module. App.tsx lazy-
// loads it by its own path instead.

export { CHOICE_INDENT, ChoiceCheckbox, ChoiceList, type ChoiceCheckboxProps, type ChoiceListChoice, type ChoiceListProps } from './choice-list'
export { ConfirmDelete, type ConfirmDeleteProps } from './confirm-delete'
export { DetailsLayout, type DetailsLayoutProps } from './details-layout'
export { EmptyState, type EmptyStateProps } from './empty-state'
export { FolderTree, type FolderTreeProps, type TreeNode } from './folder-tree'
export { FormRow, type FormRowProps } from './form-row'
export { FormSection, type FormSectionProps } from './form-section'
export {
  IndexTable,
  RowActions,
  type IndexTableProps,
  type RowAction,
  type RowActionsProps,
} from './index-table'
export { IndexFilters, type IndexFilter, type IndexFilterOption, type IndexFiltersProps } from './index-filters'
export { LoadError, RefreshFailedNote, type LoadErrorProps, type RefreshFailedNoteProps } from './refresh-failed-note'
export { RenameDialog, type RenameDialogProps } from './rename-dialog'
export { ResourceItem, type ResourceItemProps } from './resource-item'
export { ResourceList, type ResourceListProps } from './resource-list'
export { Page, type PageAction, type PagerProps, type PagerTarget, type PageProps } from './page'
export { SettingsLayout, type SettingsLayoutProps } from './settings-layout'
export { SaveBar, type SaveBarProps } from './save-bar'
export { TreeLayout, type TreeLayoutProps } from './tree-layout'
export { WarningNote, type WarningNoteProps } from './warning-note'
export { SaveBarSlot, SAVE_BAR_SLOT_ID } from './save-bar-slot'
