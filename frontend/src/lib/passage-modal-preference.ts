import { createBooleanPreference } from '@/lib/boolean-preference'

// Whether the blog embed opens from a one-row map button instead of sitting on
// the page as the full card. Off unless the operator asks for it.
const modal = createBooleanPreference('passages.embedModal', false)

export const loadModalPreference = modal.load
export const saveModalPreference = modal.save
export const useModalPreference = modal.use
