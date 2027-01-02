import { change } from './client'
import type { EditorOffer, EditorSetup } from './editor'

export const checkEditorUpdate = () => change<EditorSetup>('POST', '/editor/update/check')

export const startEditorUpdate = (offer: EditorOffer) =>
  change<EditorSetup>('POST', '/editor/update', { version: offer.version, offer_id: offer.id, accept_license: true })

export const repairEditor = (version: string) => change<EditorSetup>('POST', '/editor/repair', { version })
