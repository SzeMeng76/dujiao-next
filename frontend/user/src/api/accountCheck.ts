import { api, userApi } from './client'
import type { AccountPlatform } from '../utils/accountIdentifiers'

export type AccountStatus = 'found' | 'suspended' | 'unknown'

export interface AccountCheckProfile {
    name?: string
    handle?: string
    bio?: string
    location?: string
    website?: string
    followers?: number
    following?: number
    tweets?: number
    verified?: boolean
    protected?: boolean
    joined_at?: string
}

export interface AccountCheckResult {
    status: AccountStatus
    detail: string
    source: string
    profile?: AccountCheckProfile | null
}

export interface AccountCheckHealth {
    ready: boolean
    requirePurchase: boolean
}

export interface AccessGrant {
    token: string
    expires_at: string
}

interface Wrapped<T> {
    data?: {
        data?: T
    }
}

const ACCESS_STORAGE_KEY = 'account_check_access'

function readGrant(): AccessGrant | null {
    try {
        const raw = localStorage.getItem(ACCESS_STORAGE_KEY)
        if (!raw) return null
        const parsed = JSON.parse(raw) as Partial<AccessGrant>
        if (!parsed?.token) return null
        if (parsed.expires_at && new Date(parsed.expires_at).getTime() <= Date.now()) {
            localStorage.removeItem(ACCESS_STORAGE_KEY)
            return null
        }
        return { token: parsed.token, expires_at: parsed.expires_at ?? '' }
    } catch {
        return null
    }
}

/** 读取本地仍有效的访问令牌；过期或损坏时返回空字符串。 */
export function loadAccessToken(): string {
    return readGrant()?.token ?? ''
}

/** 把验证结果写入本地，供查活请求携带。 */
export function saveAccessGrant(grant: AccessGrant): void {
    if (!grant?.token) return
    try {
        localStorage.setItem(ACCESS_STORAGE_KEY, JSON.stringify(grant))
    } catch {
        // 隐私模式下 localStorage 不可写，退化到内存态由页面自行持有。
    }
}

export function clearAccessGrant(): void {
    try {
        localStorage.removeItem(ACCESS_STORAGE_KEY)
    } catch {
        // ignore
    }
}

export async function checkAccount(
    platform: AccountPlatform,
    identifier: string,
    accessToken?: string,
): Promise<AccountCheckResult> {
    const response = await api.post(
        '/public/account-check',
        { platform, identifier },
        accessToken ? { headers: { 'X-Account-Check-Token': accessToken } } : undefined,
    )
    return (response as Wrapped<AccountCheckResult>).data?.data as AccountCheckResult
}

/** 游客用订单号 + 下单邮箱换取访问令牌。 */
export async function verifyGuestOrder(orderNo: string, email: string): Promise<AccessGrant> {
    const response = await api.post('/public/account-check/verify', { order_no: orderNo, email })
    return (response as Wrapped<AccessGrant>).data?.data as AccessGrant
}

/** 已登录用户免填订单号，按名下已支付订单换取访问令牌。 */
export async function verifyUserOrders(): Promise<AccessGrant> {
    const response = await userApi.post('/account-check/verify')
    return (response as Wrapped<AccessGrant>).data?.data as AccessGrant
}

export async function accountCheckHealth(): Promise<AccountCheckHealth> {
    try {
        const response = await api.get('/public/account-check/health', { silentBusinessError: true })
        const data = (response as Wrapped<{ ready?: boolean; require_purchase?: boolean }>).data?.data
        return {
            ready: Boolean(data?.ready),
            requirePurchase: data?.require_purchase !== false,
        }
    } catch {
        return { ready: false, requirePurchase: true }
    }
}
