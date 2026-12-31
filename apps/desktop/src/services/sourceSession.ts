import { invoke } from '@tauri-apps/api/core'
import { call, CoreError, sessionToken } from './core'

export const VERIFY_URL = 'https://supjav.com/zh/'

export function needsVerification(source: string) {
  return source === 'supjav'
}

export function isChallenge(error: unknown): boolean {
  return error instanceof CoreError && error.code === 'challenge_required'
}

export interface VerificationStatus {
  verified: boolean
  savedAt?: number
  expiresAt?: number
}

export interface CapturedSession {
  cookie: string
  userAgent: string
  url: string
}

export function openVerificationWindow() {
  return invoke<void>('source_verify_open', { session: sessionToken() })
}

export function captureVerification() {
  return invoke<CapturedSession>('source_verify_capture')
}

export function closeVerificationWindow() {
  return invoke<void>('source_verify_close').catch(() => {})
}

export function sessionStatus(source: string) {
  return call<VerificationStatus>('sourceSessionStatus', { source })
}

export function saveSession(source: string, cookie: string, userAgent = '', expiresAt = 0) {
  return call<VerificationStatus>('sourceSessionSave', { source, cookie, userAgent, expiresAt })
}

export function clearSession(source: string) {
  return call<VerificationStatus>('sourceSessionClear', { source })
}
