/**
 * Card-secret formatting helpers for the admin import flow.
 *
 * Logic adapted from the public client-side tool at 5ee.ee/tools/card-formatter:
 * auto-detect the delimiter between fields (----, |, Tab, :, comma, semicolon),
 * split each line into columns, then rebuild every line from a {1}/{2}/…
 * template so fields can be extracted or reordered before the secrets are
 * stored. Two upstream quirks are also cleaned up by default: leading list
 * numbering ("1. ", "2、", "(3) ") and empty trailing columns left by a
 * trailing delimiter ("a|b|c|"). Everything runs locally; no secret ever
 * leaves the browser here.
 */

export const CARD_SECRET_MAX_INPUT_CHARS = 2 * 1024 * 1024
export const CARD_SECRET_MAX_LINES = 20000
export const CARD_SECRET_MAX_TEMPLATE_LEN = 256

export const CARD_SECRET_DELIMITER_CANDIDATES = ['----', '|', '\t', ':', ',', ';'] as const

export type CardSecretFormatErrorCode = 'too-large' | 'too-many-lines' | 'template-too-long'

export class CardSecretFormatError extends Error {
  readonly code: CardSecretFormatErrorCode

  constructor(code: CardSecretFormatErrorCode) {
    super(code)
    this.name = 'CardSecretFormatError'
    this.code = code
  }
}

export interface ParseSecretLinesOptions {
  /** 'auto' detects from the text; '\\t' is accepted as an alias for a real tab. */
  delimiter?: string | 'auto'
  trim?: boolean
  dedup?: boolean
  skipEmpty?: boolean
  /** Remove leading list numbering such as "1. ", "2、" or "(3) ". Defaults to true. */
  stripLineNumbers?: boolean
  /** Drop empty fields produced by a trailing delimiter ("a|b|" -> ["a", "b"]). Defaults to true. */
  dropTrailingEmptyColumns?: boolean
}

export interface ParsedSecretLines {
  rows: string[][]
  delimiter: string
  maxCols: number
  dupCount: number
  emptyCount: number
  strippedLineNumbers: number
  droppedTrailingEmptyColumns: number
}

export interface FormatSecretTextOptions extends ParseSecretLinesOptions {
  template?: string
}

export interface FormattedSecretText {
  text: string
  lines: string[]
  rows: string[][]
  delimiter: string
  maxCols: number
  dupCount: number
  emptyCount: number
  strippedLineNumbers: number
  droppedTrailingEmptyColumns: number
}

/** Sample upstream lines used by the assistant's "load sample" action. */
export const CARD_SECRET_FORMAT_SAMPLE = [
  'alice----s3cret----AAABBB----alice@gmail.com',
  'bob----hunter2----CCCddd----bob@gmail.com',
  'alice----s3cret----AAABBB----alice@gmail.com',
  'carol----pw1234----EEEfff----carol@gmail.com',
].join('\n')

function resolveDelimiter(delimiter: string | 'auto', text: string): string {
  if (delimiter === 'auto') return detectDelimiter(text)
  if (delimiter === '\\t') return '\t'
  return delimiter
}

/**
 * Leading list numbering pasted from upstream sheets: "1. ", "10) ", "2、",
 * "(3) ", "[4] ". The separator after the digits must be followed by
 * whitespace or end-of-line, so values like "1.5----x" or "2024.01----x"
 * are left untouched.
 */
const LINE_NUMBER_PREFIX_RE = /^\s*(?:\(\d{1,6}\)|\[\d{1,6}\]|\d{1,6}(?:[.．)）](?=\s|$)|、))\s*/

export function stripLineNumberPrefix(line: string): string {
  return String(line || '').replace(LINE_NUMBER_PREFIX_RE, '')
}

/** Pick the candidate delimiter that splits the sampled lines most consistently. */
export function detectDelimiter(text: string): string {
  const sample = String(text || '')
    .split(/\r?\n/)
    .filter((line) => line.trim())
    .slice(0, 10)
  if (!sample.length) return '----'

  let best: string = '----'
  let bestScore = -1
  for (const delim of CARD_SECRET_DELIMITER_CANDIDATES) {
    const counts = sample.map((line) => line.split(delim).length - 1)
    const total = counts.reduce((sum, n) => sum + n, 0)
    if (total === 0) continue
    const min = Math.min(...counts)
    const score = min > 0 ? total * 2 + min * 10 : total
    if (score > bestScore) {
      bestScore = score
      best = delim
    }
  }
  return best
}

/** Split pasted text into per-line columns, with the same guards the source tool applies. */
export function parseSecretLines(text: string, options: ParseSecretLinesOptions = {}): ParsedSecretLines {
  const {
    delimiter = 'auto',
    trim = true,
    dedup = true,
    skipEmpty = true,
    stripLineNumbers = true,
    dropTrailingEmptyColumns = true,
  } = options
  const raw = String(text || '')
  if (raw.length > CARD_SECRET_MAX_INPUT_CHARS) {
    throw new CardSecretFormatError('too-large')
  }
  const rawLines = raw.split(/\r?\n/)
  if (rawLines.length > CARD_SECRET_MAX_LINES) {
    throw new CardSecretFormatError('too-many-lines')
  }

  const effectiveDelim = resolveDelimiter(delimiter, raw)
  const seen = new Set<string>()
  const rows: string[][] = []
  let maxCols = 0
  let dupCount = 0
  let emptyCount = 0
  let strippedLineNumbers = 0
  let droppedTrailingEmptyColumns = 0

  for (const rawLine of rawLines) {
    let line = trim ? rawLine.trim() : rawLine
    if (stripLineNumbers) {
      const stripped = stripLineNumberPrefix(line)
      if (stripped !== line) strippedLineNumbers++
      line = trim ? stripped.trim() : stripped
    }
    if (!line) {
      emptyCount++
      if (!skipEmpty) rows.push([''])
      continue
    }
    const cols = line.split(effectiveDelim).map((col) => (trim ? col.trim() : col))
    if (dropTrailingEmptyColumns) {
      while (cols.length > 1 && cols[cols.length - 1]!.trim() === '') {
        cols.pop()
        droppedTrailingEmptyColumns++
      }
    }
    if (dedup) {
      // Dedup on the normalized columns so lines differing only by list
      // numbering or a trailing delimiter still collapse to one secret.
      const key = cols.join('\u0000')
      if (seen.has(key)) {
        dupCount++
        continue
      }
      seen.add(key)
    }
    if (cols.length > maxCols) maxCols = cols.length
    rows.push(cols)
  }

  return { rows, delimiter: effectiveDelim, maxCols, dupCount, emptyCount, strippedLineNumbers, droppedTrailingEmptyColumns }
}

/**
 * Rebuild each row from a template like `{1}----{2}`.
 *
 * A template with no `{n}` placeholder is treated as a separator instead:
 * every column is joined with it (`--` -> `a--b--c`, empty -> `a----b----c`).
 * Treating a bare separator as a literal template would reduce every row to
 * just that separator, which is how `--` used to swallow the whole secret.
 */
export function applyTemplate(rows: string[][], template: string): string[] {
  const tpl = String(template || '').trim()
  if (tpl.length > CARD_SECRET_MAX_TEMPLATE_LEN) {
    throw new CardSecretFormatError('template-too-long')
  }
  if (!tpl || !/\{\d+\}/.test(tpl)) {
    const separator = tpl || '----'
    return rows.map((cols) => cols.join(separator))
  }
  return rows.map((cols) =>
    tpl.replace(/\{(\d+)\}/g, (_, n: string) => {
      const idx = Number(n) - 1
      const value = idx >= 0 && idx < cols.length ? cols[idx] : undefined
      return value ?? ''
    }),
  )
}

/** Full pipeline: parse the raw text, then format it with the template. */
export function formatSecretText(text: string, options: FormatSecretTextOptions = {}): FormattedSecretText {
  const parsed = parseSecretLines(text, options)
  const lines = applyTemplate(parsed.rows, options.template ?? '')
  return {
    text: lines.join('\n'),
    lines,
    rows: parsed.rows,
    delimiter: parsed.delimiter,
    maxCols: parsed.maxCols,
    dupCount: parsed.dupCount,
    emptyCount: parsed.emptyCount,
    strippedLineNumbers: parsed.strippedLineNumbers,
    droppedTrailingEmptyColumns: parsed.droppedTrailingEmptyColumns,
  }
}
