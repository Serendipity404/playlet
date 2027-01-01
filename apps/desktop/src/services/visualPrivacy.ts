import { inject, type ComputedRef, type InjectionKey } from 'vue'
import type { Source } from './media'

export const visualPrivacyKey = 'visualPrivacy'

interface VisualPrivacy {
  enabled: ComputedRef<boolean>
  pending: ComputedRef<boolean>
  obscures: (source: string) => boolean
  toggle: () => Promise<void>
}

export const visualPrivacyContext: InjectionKey<VisualPrivacy> = Symbol('visualPrivacy')

export function useVisualPrivacy() {
  return inject(visualPrivacyContext, undefined)
}

export function obscuresVisual(enabled: boolean, source: string, sources: readonly Source[]) {
  if (!enabled || source === 'playlet') return false
  const info = sources.find(item => item.id === source)
  return !info || info.adult === true
}
