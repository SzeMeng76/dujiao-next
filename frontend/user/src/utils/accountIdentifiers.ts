/**
 * 账号查活的本地标识解析。
 *
 * 只从用户粘贴的整行文本里抠出「可以公开查询的账号标识」：
 * 用户名、UID、主页链接、Gmail 地址。密码、Cookie 等字段一律不提取，
 * 也不会发给后端。解析失败时返回 issue，由页面提示用户手动标注。
 */

export type AccountPlatform = 'facebook' | 'instagram' | 'x' | 'gmail' | 'threads' | 'tiktok' | 'github' | 'reddit'

export interface IdentifierMatch {
    identifier: string
    type: string
}

export interface ParseOutcome {
    match: IdentifierMatch | null
    issue?: string
}

interface PlatformRule {
    hosts: string[]
    name: RegExp
    labels: string
    reserved: string[]
}

const rules: Record<Exclude<AccountPlatform, 'gmail'>, PlatformRule> = {
    facebook: {
        hosts: ['facebook.com', 'fb.com'],
        name: /^(?:\d{9,20}|[a-z\d][a-z\d.]{2,48}[a-z\d])$/i,
        labels: '用户名|账号|用户|user(?:[ _-]?name)?|handle|fb',
        reserved: ['login', 'login.php', 'profile.php', 'checkpoint', 'marketplace', 'privacy', 'settings', 'share', 'sharer.php', 'watch', 'groups', 'events'],
    },
    instagram: {
        hosts: ['instagram.com'],
        name: /^[a-z\d_](?:[a-z\d_.]{0,28}[a-z\d_])?$/i,
        labels: '用户名|账号|用户|user(?:[ _-]?name)?|handle|instagram|insta|ig|ins',
        reserved: ['p', 'reel', 'reels', 'stories', 'explore', 'accounts', 'direct', 'about'],
    },
    x: {
        hosts: ['x.com', 'twitter.com'],
        name: /^[a-z\d_]{1,15}$/i,
        labels: '用户名|账号|用户|user(?:[ _-]?name)?|handle|screen[ _-]?name|twitter|推特|x',
        reserved: ['home', 'search', 'explore', 'intent', 'i', 'login', 'settings', 'share'],
    },
    threads: {
        hosts: ['threads.com', 'threads.net'],
        name: /^[a-z\d_](?:[a-z\d_.]{0,28}[a-z\d_])?$/i,
        labels: '用户名|账号|用户|user(?:[ _-]?name)?|handle|threads',
        reserved: ['search', 'login', 'settings', 'explore', 'about'],
    },
    tiktok: {
        hosts: ['tiktok.com'],
        name: /^[a-z\d_](?:[a-z\d_.]{0,22}[a-z\d_])?$/i,
        labels: '用户名|账号|用户|user(?:[ _-]?name)?|handle|unique[ _-]?id|tiktok|抖音(?:号)?',
        reserved: ['explore', 'login', 'tag', 'music', 'discover', 'about'],
    },
    github: {
        hosts: ['github.com'],
        // GitHub 用户名：字母数字和连字符，不能以下划线开头或结尾，最长 39。
        name: /^[a-z\d](?:[a-z\d]|-(?=[a-z\d])){0,38}$/i,
        labels: '用户名|账号|用户|user(?:[ _-]?name)?|handle|login|github',
        reserved: ['login', 'signup', 'features', 'pricing', 'marketplace', 'explore', 'topics', 'settings', 'orgs', 'sponsors', 'about', 'contact', 'collections', 'trending', 'notifications', 'new', 'issues', 'pulls', 'search'],
    },
    reddit: {
        hosts: ['reddit.com', 'old.reddit.com'],
        // Reddit 用户名：3–20 位字母数字、下划线或连字符。
        name: /^[a-z\d_-]{3,20}$/i,
        labels: '用户名|账号|用户|user(?:[ _-]?name)?|handle|reddit',
        reserved: ['user', 'u', 'r', 'search', 'login', 'settings', 'submit', 'wiki', 'about'],
    },
}

const profileUrlPattern = /(?:https?:\/\/)?(?:www\.|m\.|mobile\.)?(?:facebook\.com|fb\.com|instagram\.com|x\.com|twitter\.com|threads\.(?:com|net)|tiktok\.com|github\.com|(?:old\.)?reddit\.com)\/[^\s<>"'|;，；,。)}\]?]+/gi
const gmailPattern = /[a-z\d._%+-]+@gmail\.com/gi
const secondaryMailPattern = /恢复|备用|辅助|recover|backup|secondary|alternate/i

const toBool = (value: string | undefined) => Boolean(value)

function normalizeHost(host: string): string {
    return host.toLowerCase().replace(/^www\./, '')
}

function validName(name: string, rule: PlatformRule): string | null {
    const value = name.replace(/^@/, '').trim()
    if (!value || value.includes('.') && value.startsWith('.') ) return null
    if (!rule.name.test(value)) return null
    if (rule.reserved.includes(value.toLowerCase())) return null
    return value
}

function parseProfile(raw: string, platform: AccountPlatform): IdentifierMatch | null {
    if (platform === 'gmail') return null
    const rule = rules[platform]

    let parsed: URL
    try {
        parsed = new URL(/^https?:\/\//i.test(raw) ? raw : `https://${raw}`)
    } catch {
        return null
    }
    if (!rule.hosts.includes(normalizeHost(parsed.hostname))) return null

    const parts = parsed.pathname.split('/').filter(Boolean)
    if (platform === 'facebook') {
        if (parts[0]?.toLowerCase() === 'profile.php') {
            const uid = parsed.searchParams.get('id') ?? ''
            return /^\d{9,20}$/.test(uid) ? { identifier: uid, type: 'UID' } : null
        }
        const peopleId = parts[2]
        if (parts[0] === 'people' && parts.length === 3 && peopleId && /^\d{9,20}$/.test(peopleId)) {
            return { identifier: peopleId, type: 'UID' }
        }
    }
    if (platform === 'x' && parts[0] === 'i' && parts[1] === 'user' && /^\d{1,19}$/.test(parts[2] ?? '')) {
        return { identifier: `id:${parts[2]}`, type: 'UID' }
    }

    let candidate = parts[0] ?? ''
    if (platform === 'reddit') {
        const first = parts[0] ?? ''
        if ((first === 'user' || first === 'u') && parts[1]) {
            candidate = parts[1]
        } else if (['r', 'search', 'login', 'settings', 'submit', 'wiki', 'about'].includes(first)) {
            return null
        }
    }
    if (platform === 'threads' || platform === 'tiktok') {
        if (!candidate.startsWith('@')) return null
        candidate = candidate.slice(1)
    } else if (platform === 'x' && ['status', 'i'].includes(candidate)) {
        return null
    } else if (platform === 'instagram' && ['p', 'reel', 'reels', 'stories', 'explore'].includes(candidate)) {
        return null
    }

    const name = validName(candidate, rule)
    if (!name) return null
    return { identifier: name, type: '主页链接' }
}

function fromLabeledField(line: string, platform: AccountPlatform): IdentifierMatch | null {
    if (platform === 'gmail') return null
    const rule = rules[platform]
    const pattern = new RegExp(`(?:^|[\\s|,;，；:：])['"]?(?:${rule.labels})['"]?\\s*[:：=]\\s*['"]?([^\\s"'|;,，；:：)}\\]]+)`, 'gi')

    for (const match of line.matchAll(pattern)) {
        const raw = match[1]
        if (!raw) continue
        const name = validName(raw, rule)
        if (!name) continue
        const isUid = platform === 'facebook' && /^\d{9,20}$/.test(name)
        return { identifier: name, type: isUid ? 'UID' : '用户名' }
    }
    return null
}

function fromMention(line: string, platform: AccountPlatform): IdentifierMatch | null {
    if (platform === 'gmail') return null
    const rule = rules[platform]
    for (const match of line.matchAll(/(?:^|[\s|,;，；:：(（])@([a-z\d_][a-z\d_.]{0,49})(?![a-z\d_.-])/gi)) {
        const raw = match[1]
        if (!raw) continue
        const name = validName(raw.replace(/\.$/, ''), rule)
        if (name) return { identifier: name, type: '用户名' }
    }
    return null
}

function bareToken(line: string): string {
    const text = line.trim()
    // 卡密常为冒号或连续横线分隔的多字段：`用户名:密码:邮箱:邮箱密码` / `用户名---密码---邮箱---邮箱密码`。
    // 按空白/竖线切分会把整行当成一个 token，导致首字段用户名校验失败；这里只取第一个字段作候选标识，
    // 密码等后续字段不提取、也不外发。链接的 :// 不是分隔符，否则 https 会被误当用户名，所以 http(s)
    // 开头的行不走这条；首字段带空白/斜杠也不是纯卡密行，回落原逻辑。单个横线不切，避免 GitHub 用户名带连字符。
    if (!/^https?:\/\//i.test(text) && /[:：]|-{3,}/.test(text)) {
        const first = text.split(/[:：]|-{3,}/)[0]?.trim().replace(/^[`'"]+|[`'"]+$/g, '') ?? ''
        if (first && !/\s/.test(first) && !first.includes('/') && !first.includes('\\')) {
            return first
        }
    }
    return text.split(/[\s|,;，；、]+/)[0]?.replace(/^[`'"]+|[`'"]+$/g, '') ?? ''
}

function gmailFrom(line: string): string | null {
    const matches = Array.from(line.matchAll(gmailPattern))
    for (const match of matches) {
        const index = match.index ?? 0
        const before = line.slice(0, index)
        if (secondaryMailPattern.test(before)) continue

        const [local] = match[0].toLowerCase().split('@')
        if (!local || local.length < 6 || local.length > 30) continue
        if (!/^[a-z\d]+(?:\.[a-z\d]+)*(?:\+[a-z\d._-]+)?$/.test(local)) continue
        return match[0].toLowerCase()
    }
    return null
}

export function identifierFrom(line: string, platform: AccountPlatform): ParseOutcome {
    const text = line.trim()
    if (!text) return { match: null }

    if (platform === 'gmail') {
        const address = gmailFrom(text)
        return address
            ? { match: { identifier: address, type: 'Gmail 地址' } }
            : { match: null, issue: '没有识别到 Gmail 主邮箱地址' }
    }

    const rule = rules[platform]

    for (const match of text.matchAll(profileUrlPattern)) {
        const parsed = parseProfile(match[0], platform)
        if (parsed) return { match: parsed }
    }

    const labelled = fromLabeledField(text, platform)
    if (labelled) return { match: labelled }

    const mention = fromMention(text, platform)
    if (mention) return { match: mention }

    if (platform === 'reddit') {
        const prefixed = text.match(/(?:^|\s)(?:u|user)\/([a-z\d_-]{3,20})\b/i)
        const name = prefixed?.[1] ? validName(prefixed[1], rule) : null
        if (name) return { match: { identifier: name, type: '用户名' } }
    }

    const bare = bareToken(text)
    if (bare) {
        if (platform === 'facebook' && /^\d{9,20}$/.test(bare)) {
            return { match: { identifier: bare, type: 'UID' } }
        }
        if (platform === 'x' && /^\d{16,19}$/.test(bare)) {
            return { match: { identifier: `id:${bare}`, type: 'UID' } }
        }
        const name = validName(bare, rule)
        if (name) return { match: { identifier: name, type: '用户名' } }
    }

    return { match: null, issue: '没有识别到该平台支持的账号标识' }
}

export function linesFrom(text: string): string[] {
    return text
        .split(/\r\n|[\r\n]/)
        .map((line) => line.trim())
        .filter(toBool)
}

export function displayIdentifier(identifier: string | null): string {
    return identifier?.replace(/^id:/, '') ?? ''
}
