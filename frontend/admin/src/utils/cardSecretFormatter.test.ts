import { describe, expect, it } from 'vitest'
import {
  applyTemplate,
  CARD_SECRET_MAX_TEMPLATE_LEN,
  CardSecretFormatError,
  detectDelimiter,
  formatSecretText,
  parseSecretLines,
  stripLineNumberPrefix,
} from './cardSecretFormatter'

// 上游发货文本什么分隔符都有：批量录入前先在浏览器里整理成自己的格式。
// 这组用例锁住工具页（5ee.ee card-formatter）的核心行为：自动识别分隔符、
// 按 {1}/{2} 模板提取重排、去重去空行，以及超限时明确报错而不是静默截断。
describe('detectDelimiter', () => {
  it('识别 ----、|、:、Tab、逗号、分号', () => {
    expect(detectDelimiter('a----b----c\nd----e----f')).toBe('----')
    expect(detectDelimiter('a|b|c\nd|e|f')).toBe('|')
    expect(detectDelimiter('a:b:c\nd:e:f')).toBe(':')
    expect(detectDelimiter('a\tb\tc\nd\te\tf')).toBe('\t')
    expect(detectDelimiter('a,b,c\nd,e,f')).toBe(',')
    expect(detectDelimiter('a;b;c\nd;e;f')).toBe(';')
  })

  it('空文本回落到 ----', () => {
    expect(detectDelimiter('')).toBe('----')
    expect(detectDelimiter('\n\n')).toBe('----')
  })

  it('所有行都能拆开的分隔符优先于只在一行里出现的', () => {
    // 冒号只在第一行出现（时间戳一类），---- 在每行都出现，应选后者。
    const text = 'user----pass----12:30\nuser2----pass2----13:45'
    expect(detectDelimiter(text)).toBe('----')
  })
})

describe('parseSecretLines', () => {
  it('自动识别并拆列，统计列数与空行', () => {
    const parsed = parseSecretLines('a----b----c\n\nd----e')
    expect(parsed.delimiter).toBe('----')
    expect(parsed.rows).toEqual([
      ['a', 'b', 'c'],
      ['d', 'e'],
    ])
    expect(parsed.maxCols).toBe(3)
    expect(parsed.emptyCount).toBe(1)
  })

  it('默认按整行去重并计数，关闭后保留重复行', () => {
    const text = 'a----b\na----b\nc----d'
    expect(parseSecretLines(text).rows).toHaveLength(2)
    expect(parseSecretLines(text).dupCount).toBe(1)
    expect(parseSecretLines(text, { dedup: false }).rows).toHaveLength(3)
    expect(parseSecretLines(text, { dedup: false }).dupCount).toBe(0)
  })

  it('字段顺序不同不算重复', () => {
    const parsed = parseSecretLines('a----b\nb----a')
    expect(parsed.rows).toHaveLength(2)
  })

  it('默认去除行首编号（1. / 1、 / (1) / [1] / 1)），关闭后保留', () => {
    const parsed = parseSecretLines('1. a----b\n2、c----d\n(3) e----f\n[4] g----h\n10) i----j')
    expect(parsed.rows.map((row) => row[0])).toEqual(['a', 'c', 'e', 'g', 'i'])
    expect(parsed.strippedLineNumbers).toBe(5)
    const kept = parseSecretLines('1. a----b', { stripLineNumbers: false })
    expect(kept.rows[0]![0]).toBe('1. a')
    expect(kept.strippedLineNumbers).toBe(0)
  })

  it('行首编号不误伤小数与日期型字段', () => {
    expect(stripLineNumberPrefix('1.5----x')).toBe('1.5----x')
    expect(stripLineNumberPrefix('2024.01.01----x')).toBe('2024.01.01----x')
    expect(stripLineNumberPrefix('1. alice')).toBe('alice')
  })

  it('去编号后重复行仍能去重（编号不同、内容相同）', () => {
    const parsed = parseSecretLines('1. a----b\n2. a----b\n3. c----d')
    expect(parsed.rows).toEqual([
      ['a', 'b'],
      ['c', 'd'],
    ])
    expect(parsed.dupCount).toBe(1)
  })

  it('默认去掉行尾多余分隔符产生的空列，关闭后保留', () => {
    const parsed = parseSecretLines('a|b|c|', { delimiter: '|' })
    expect(parsed.rows).toEqual([['a', 'b', 'c']])
    expect(parsed.maxCols).toBe(3)
    expect(parsed.droppedTrailingEmptyColumns).toBe(1)
    expect(parseSecretLines('a|b||', { delimiter: '|' }).rows).toEqual([['a', 'b']])
    const kept = parseSecretLines('a|b|', { delimiter: '|', dropTrailingEmptyColumns: false })
    expect(kept.rows).toEqual([['a', 'b', '']])
    expect(kept.droppedTrailingEmptyColumns).toBe(0)
  })

  it('trim 默认开启，去掉行首尾与字段两侧空格', () => {
    expect(parseSecretLines('  a  ----  b  ').rows).toEqual([['a', 'b']])
    expect(parseSecretLines('  a  ----  b  ', { trim: false }).rows).toEqual([['  a  ', '  b  ']])
  })

  it('显式分隔符与自定义分隔符生效，\\t 别名转为真 Tab', () => {
    expect(parseSecretLines('a|b|c', { delimiter: '|' }).rows).toEqual([['a', 'b', 'c']])
    expect(parseSecretLines('a::b::c', { delimiter: '::' }).rows).toEqual([['a', 'b', 'c']])
    expect(parseSecretLines('a\tb', { delimiter: '\\t' }).delimiter).toBe('\t')
  })

  it('只有一行普通卡密时原样单列', () => {
    expect(parseSecretLines('ABCD-1234-EFGH').rows).toEqual([['ABCD-1234-EFGH']])
  })

  it('超限抛错而不是截断', () => {
    expect(() => parseSecretLines('a'.repeat(2 * 1024 * 1024 + 1))).toThrowError(
      expect.objectContaining({ code: 'too-large' }),
    )
    expect(() => parseSecretLines('a\n'.repeat(20001))).toThrowError(
      expect.objectContaining({ code: 'too-many-lines' }),
    )
    try {
      parseSecretLines('a'.repeat(2 * 1024 * 1024 + 1))
      expect.unreachable()
    } catch (err) {
      expect(err).toBeInstanceOf(CardSecretFormatError)
    }
  })
})

describe('applyTemplate', () => {
  const rows = [
    ['alice', 's3cret', 'AAABBB', 'alice@gmail.com'],
    ['bob', 'hunter2'],
  ]

  it('空模板按原列以 ---- 输出', () => {
    expect(applyTemplate(rows, '')).toEqual([
      'alice----s3cret----AAABBB----alice@gmail.com',
      'bob----hunter2',
    ])
  })

  it('按模板重排与更换连接符', () => {
    expect(applyTemplate(rows, '{2}:{1}')[0]).toBe('s3cret:alice')
    expect(applyTemplate(rows, '{1}----{2}----{4}')[0]).toBe('alice----s3cret----alice@gmail.com')
  })

  it('没有占位符的模板当连接符：整行按原列连接，而不是只输出连接符本身', () => {
    expect(applyTemplate(rows, '--')).toEqual([
      'alice--s3cret--AAABBB--alice@gmail.com',
      'bob--hunter2',
    ])
    expect(applyTemplate(rows, '----')[0]).toBe('alice----s3cret----AAABBB----alice@gmail.com')
    expect(applyTemplate(rows, ':')[0]).toBe('alice:s3cret:AAABBB:alice@gmail.com')
  })

  it('含有占位符时仍是整行模板，连接符只是字面量', () => {
    expect(applyTemplate(rows, '{1}--{2}')[0]).toBe('alice--s3cret')
  })

  it('只提取指定列，越界列输出为空串', () => {
    expect(applyTemplate(rows, '{3}')).toEqual(['AAABBB', ''])
    expect(applyTemplate(rows, '{1}')).toEqual(['alice', 'bob'])
  })

  it('模板过长抛错', () => {
    expect(() => applyTemplate(rows, 'x'.repeat(CARD_SECRET_MAX_TEMPLATE_LEN + 1))).toThrowError(
      expect.objectContaining({ code: 'template-too-long' }),
    )
  })
})

describe('formatSecretText', () => {
  it('一步完成识别、拆分、重排、去重', () => {
    const raw = [
      'alice----s3cret----AAABBB----alice@gmail.com',
      'bob----hunter2----CCCddd----bob@gmail.com',
      'alice----s3cret----AAABBB----alice@gmail.com',
    ].join('\n')
    const out = formatSecretText(raw, { template: '{1}:{2}:{3}' })
    expect(out.delimiter).toBe('----')
    expect(out.dupCount).toBe(1)
    expect(out.text).toBe('alice:s3cret:AAABBB\nbob:hunter2:CCCddd')
  })

  it('上游是 | 分隔、只要第 3 列 2FA 的场景', () => {
    const out = formatSecretText('u1|p1|token1\nu2|p2|token2', { template: '{3}' })
    expect(out.text).toBe('token1\ntoken2')
  })

  it('上游编号列表 + 行尾多余 |：去编号、去尾随空列后按 ---- 输出', () => {
    const raw = [
      '1. alice@example.com|pw1|vault1@hotmail.com|aaaa bbbb cccc|',
      '2. bob@example.com|pw2|vault2@hotmail.com|dddd eeee|',
      '10. carol@example.com|pw3|vault3@hotmail.com|ffff gggg|',
    ].join('\n')
    const expected = [
      'alice@example.com----pw1----vault1@hotmail.com----aaaa bbbb cccc',
      'bob@example.com----pw2----vault2@hotmail.com----dddd eeee',
      'carol@example.com----pw3----vault3@hotmail.com----ffff gggg',
    ].join('\n')
    const byDefault = formatSecretText(raw)
    expect(byDefault.delimiter).toBe('|')
    expect(byDefault.maxCols).toBe(4)
    expect(byDefault.strippedLineNumbers).toBe(3)
    expect(byDefault.droppedTrailingEmptyColumns).toBe(3)
    expect(byDefault.text).toBe(expected)
    // The user's own template against the cleaned columns gives the same result.
    expect(formatSecretText(raw, { template: '{1}----{2}----{3}----{4}' }).text).toBe(expected)
  })
})
