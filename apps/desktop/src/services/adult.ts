import { call, type Channel } from './core'

export interface AdultStatus {
  channel: Channel
  family: boolean
  configured: boolean
  unlocked: boolean
}

export function adultStatus() {
  return call<AdultStatus>('adultStatus')
}

export function adultSetup(pin: string, confirm18: boolean) {
  if (confirm18 !== true) throw new Error('请先确认已满 18 周岁')
  return call<AdultStatus>('adultSetup', { pin, confirm18 })
}

export function adultUnlock(pin: string, confirm18: boolean) {
  if (confirm18 !== true) throw new Error('请先确认已满 18 周岁')
  return call<AdultStatus>('adultUnlock', { pin, confirm18: true })
}

export function adultLock() {
  return call<AdultStatus>('adultLock')
}

export function validPin(pin: string) {
  return /^\d{4,12}$/.test(pin)
}

export function adultStateLabel(status?: AdultStatus) {
  if (!status) return ''
  if (status.family || status.channel === 'family') return '家庭版不提供限制级站源'
  if (!status.configured) return '尚未设置限制级 PIN'
  return status.unlocked ? '限制级站源已解锁' : '限制级站源已锁定'
}
