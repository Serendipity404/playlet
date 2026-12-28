import { beforeEach, expect, it, vi } from 'vitest'
import { call } from '../src/services/core'
import { adultLock, adultSetup, adultStateLabel, adultStatus, adultUnlock, validPin, type AdultStatus } from '../src/services/adult'

vi.mock('../src/services/core', () => ({ call: vi.fn() }))
const request = vi.mocked(call)
const locked: AdultStatus = { channel: 'personal', family: false, configured: true, unlocked: false }
const unlocked: AdultStatus = { ...locked, unlocked: true }

beforeEach(() => { request.mockReset() })

it('reads and changes the adult PIN state through backend actions', async () => {
  request.mockResolvedValueOnce(locked)
  expect(await adultStatus()).toEqual(locked)
  expect(request).toHaveBeenLastCalledWith('adultStatus')

  request.mockResolvedValueOnce(unlocked)
  expect(await adultSetup('1234', true)).toEqual(unlocked)
  expect(request).toHaveBeenLastCalledWith('adultSetup', { pin: '1234', confirm18: true })

  request.mockResolvedValueOnce(unlocked)
  expect(await adultUnlock('1234', true)).toEqual(unlocked)
  expect(request).toHaveBeenLastCalledWith('adultUnlock', { pin: '1234', confirm18: true })

  request.mockResolvedValueOnce(locked)
  expect(await adultLock()).toEqual(locked)
  expect(request).toHaveBeenLastCalledWith('adultLock')
})

it('requires the 18+ confirmation before unlocking', async () => {
  expect(() => adultSetup('1234', false)).toThrow('请先确认已满 18 周岁')
  expect(() => adultUnlock('1234', false)).toThrow('请先确认已满 18 周岁')
  expect(request).not.toHaveBeenCalled()
})

it('validates 4 to 12 digit numeric PINs', () => {
  expect(validPin('1234')).toBe(true)
  expect(validPin('123456789012')).toBe(true)
  expect(validPin('123')).toBe(false)
  expect(validPin('1234567890123')).toBe(false)
  expect(validPin('12a4')).toBe(false)
  expect(validPin('')).toBe(false)
})

it('labels family, unconfigured, locked and unlocked states', () => {
  expect(adultStateLabel()).toBe('')
  expect(adultStateLabel({ channel: 'family', family: true, configured: false, unlocked: false })).toBe('家庭版不提供限制级站源')
  expect(adultStateLabel({ channel: 'personal', family: true, configured: false, unlocked: false })).toBe('家庭版不提供限制级站源')
  expect(adultStateLabel({ ...locked, configured: false })).toBe('尚未设置限制级 PIN')
  expect(adultStateLabel(locked)).toBe('限制级站源已锁定')
  expect(adultStateLabel(unlocked)).toBe('限制级站源已解锁')
})
