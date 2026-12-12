import { api } from './client'
import type { AccountPlatform } from '../utils/accountIdentifiers'

export type AccountStatus = 'found' | 'suspended' | 'unknown'

export interface AccountCheckResult {
    status: AccountStatus
    detail: string
    source: string
}

interface Wrapped<T> {
    data?: {
        data?: T
    }
}

export async function checkAccount(platform: AccountPlatform, identifier: string): Promise<AccountCheckResult> {
    const response = await api.post('/public/account-check', { platform, identifier })
    return (response as Wrapped<AccountCheckResult>).data?.data as AccountCheckResult
}

export async function accountCheckHealth(): Promise<boolean> {
    try {
        const response = await api.get('/public/account-check/health', { silentBusinessError: true })
        return Boolean((response as Wrapped<{ ready?: boolean }>).data?.data?.ready)
    } catch {
        return false
    }
}
