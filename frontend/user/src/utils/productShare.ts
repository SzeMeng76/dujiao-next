/**
 * 商品分享（购买二维码 / 分享海报）用到的纯函数。
 * 与 DOM、Vue 无关，便于直接用 node:test 覆盖。
 */

const ILLEGAL_FILE_CHARS = '\\/:*?"<>|'

/**
 * 生成导出图片的文件名：去掉文件系统不允许的字符与控制字符，空白折叠为连字符，
 * 最多保留 40 个字符（按码点计，避免把中文或 emoji 截成半个字符）。
 * 清理后为空时回退为 product。
 */
export const buildShareFileName = (title: string, suffix: string): string => {
  const cleaned = Array.from(String(title || '').trim())
    .filter((ch) => ch.charCodeAt(0) >= 32 && !ILLEGAL_FILE_CHARS.includes(ch))
    .join('')
    .replace(/\s+/g, '-')
  const limited = Array.from(cleaned).slice(0, 40).join('')
  return `${limited || 'product'}-${suffix}.png`
}

/**
 * 按可用宽度折行，供海报标题使用。
 *
 * 优先在空白处断行（拉丁文不会切出半个单词），只有单个词本身超出宽度时才按字符折行
 * （中文标题没有空格，走这条）。measure 由调用方注入，便于脱离 canvas 测试。
 */
export const wrapText = (
  text: string,
  maxWidth: number,
  measure: (value: string) => number,
): string[] => {
  const lines: string[] = []
  for (const paragraph of String(text || '').split('\n')) {
    const tokens = paragraph.split(/(\s+)/).filter(Boolean)
    let line = ''

    for (const token of tokens) {
      if (measure(line + token) <= maxWidth) {
        line += token
        continue
      }
      if (line.trim()) lines.push(line.trimEnd())

      const word = token.trim()
      if (measure(word) <= maxWidth) {
        line = word
        continue
      }

      // 单个词超宽：退化成按字符折行
      let piece = ''
      for (const ch of Array.from(word)) {
        if (piece && measure(piece + ch) > maxWidth) {
          lines.push(piece)
          piece = ch
        } else {
          piece += ch
        }
      }
      line = piece
    }
    if (line.trim()) lines.push(line.trimEnd())
  }
  return lines
}

/** 去掉链接的协议头，用于海报右下角的站点域名展示。 */
export const displayHost = (url: string): string => {
  try {
    return new URL(url).host
  } catch {
    return String(url || '').replace(/^https?:\/\//, '').replace(/\/.*$/, '')
  }
}
