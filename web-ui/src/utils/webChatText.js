const webURLPattern = /(?:https?:\/\/[\w-]+(?:\.[\w-]+)+|(?<![\w@.-])[\w-]+(?:\.[\w-]+)*\.(?:com\.cn|net\.cn|org\.cn|gov\.cn|edu\.cn|com|cn|net|org|gov|edu|io|ai|app|dev|xyz|top|vip|club|info|biz|me|cc|tv|co|site|online|shop|cloud|tech))(?::\d{1,5})?(?:[/#?][^\s<>"'，。！？；：、（）【】《》]*)?/gi

export function formatTextLinks(value) {
  return linkifyText(String(value || ''), escapeHTML)
}

export function formatMarkdownInline(value) {
  return renderMarkdownSegment(String(value || ''), true)
}

export function renderMarkdown(value) {
  const lines = String(value || '').replace(/\r\n?/g, '\n').split('\n')
  const html = []
  const codeLines = []
  const listStack = []
  let listItemOpen = false
  let codeOpen = false
  let codeLang = ''
  const closeLists = () => {
    if (listItemOpen) {
      html.push('</li>')
      listItemOpen = false
    }
    while (listStack.length > 0) {
      html.push('</' + listStack.pop().type + '>')
    }
  }
  const closeCode = () => {
    if (codeOpen) {
      html.push(`<pre class="markdown-code"><button class="markdown-code-expand" type="button">展开</button><code${codeLang ? ` data-lang="${escapeAttribute(codeLang)}"` : ''}>${escapeHTML(codeLines.join('\n'))}</code></pre>`)
      codeLines.length = 0
      codeOpen = false
      codeLang = ''
    }
  }

  for (let index = 0; index < lines.length; index += 1) {
    const line = lines[index]
    const text = line.trim()
    if (text.startsWith('```')) {
      if (codeOpen) {
        closeCode()
      } else {
        closeLists()
        codeOpen = true
        codeLang = text.slice(3).trim()
      }
    } else if (codeOpen) {
      codeLines.push(line)
    } else {
      const table = parseMarkdownTable(lines, index)
      if (table) {
        closeLists()
        html.push(table.html)
        index = table.endIndex
      } else {
        const listItem = parseMarkdownListItem(line)
        if (listItem) {
          renderMarkdownListItem(html, listStack, listItem, () => {
            listItemOpen = false
          })
          listItemOpen = true
        } else if (text === '') {
          closeLists()
          html.push('<br>')
        } else if (/^ {0,3}([-*_])(?:\s*\1){2,}\s*$/.test(text)) {
          closeLists()
          html.push('<hr>')
        } else if (/^ {0,3}>/.test(text)) {
          closeLists()
          const quoteLines = []
          while (index < lines.length && /^\s{0,3}>/.test(lines[index])) {
            quoteLines.push(lines[index].replace(/^\s{0,3}>\s?/, ''))
            index += 1
          }
          index -= 1
          html.push(`<blockquote>${quoteLines.map((quote) => `<p>${formatMarkdownInline(quote)}</p>`).join('')}</blockquote>`)
        } else {
          closeLists()
          const heading = text.match(/^#{1,6}\s+(.+)$/)
          if (heading) {
            const level = text.match(/^#+/)[0].length
            html.push(`<h${level}>${formatMarkdownInline(heading[1].trim())}</h${level}>`)
          } else {
            html.push(`<p>${formatMarkdownInline(text)}</p>`)
          }
        }
      }
    }
  }
  closeCode()
  closeLists()
  return html.join('')
}

function parseMarkdownListItem(line) {
  const match = String(line || '').match(/^(\s*)([-+*])(?:\s+(.*))?$|^(\s*)(\d+[.)])\s+(.*)$/)
  if (!match) return null
  const indentText = match[1] ?? match[4]
  const marker = match[2] ?? match[5]
  const content = match[3] ?? match[6] ?? ''
  return {
    indent: indentText.replace(/\t/g, '    ').length,
    type: /^\d/.test(marker) ? 'ol' : 'ul',
    text: content,
    orderedStart: /^\d/.test(marker) ? Number.parseInt(marker, 10) : 0
  }
}

function renderMarkdownListItem(html, listStack, item, resetItem) {
  while (listStack.length > 0 && item.indent < listStack[listStack.length - 1].indent) {
    html.push('</li></' + listStack.pop().type + '>')
    resetItem()
  }
  if (listStack.length === 0 || item.indent > listStack[listStack.length - 1].indent) {
    const start = item.type === 'ol' && item.orderedStart > 1 ? ` start="${item.orderedStart}"` : ''
    html.push(`<${item.type}${start}>`)
    listStack.push({ indent: item.indent, type: item.type })
  } else if (listStack[listStack.length - 1].type !== item.type) {
    html.push('</li></' + listStack.pop().type + '>')
    html.push(`<${item.type}>`)
    listStack.push({ indent: item.indent, type: item.type })
  } else {
    html.push('</li>')
  }
  const task = item.text.match(/^\[([ xX])\]\s+(.*)$/)
  if (task) {
    const checked = task[1].toLowerCase() === 'x'
    html.push(`<li class="markdown-task"><input type="checkbox" disabled${checked ? ' checked' : ''}> ${formatMarkdownInline(task[2])}`)
  } else {
    html.push(`<li>${formatMarkdownInline(item.text)}`)
  }
}

function parseMarkdownTable(lines, startIndex) {
  const header = parseMarkdownTableRow(lines[startIndex])
  const separator = parseMarkdownTableRow(lines[startIndex + 1] || '')
  if (!header || !separator || header.length !== separator.length) return null

  const alignments = separator.map((cell) => {
    const value = cell.trim()
    if (!/^:?-{3,}:?$/.test(value)) return null
    if (value.startsWith(':') && value.endsWith(':')) return 'center'
    return value.endsWith(':') ? 'right' : 'left'
  })
  if (alignments.some((alignment) => !alignment)) return null

  const renderRow = (cells, tag) => {
    const normalized = cells.slice(0, header.length)
    while (normalized.length < header.length) normalized.push('')
    return `<tr>${normalized.map((cell, index) => `<${tag} class="markdown-align-${alignments[index]}">${formatMarkdownInline(cell.trim())}</${tag}>`).join('')}</tr>`
  }

  const rows = [renderRow(header, 'th')]
  let endIndex = startIndex + 1
  for (let index = startIndex + 2; index < lines.length; index += 1) {
    const row = parseMarkdownTableRow(lines[index])
    if (!row) break
    rows.push(renderRow(row, 'td'))
    endIndex = index
  }
  return {
    html: `<div class="markdown-table-wrap"><table class="markdown-table"><thead>${rows[0]}</thead><tbody>${rows.slice(1).join('')}</tbody></table></div>`,
    endIndex
  }
}

function parseMarkdownTableRow(line) {
  const source = String(line || '').trim()
  if (!source.includes('|')) return null

  const cells = []
  let cell = ''
  let inCode = false
  for (let index = 0; index < source.length; index += 1) {
    const char = source[index]
    if (char === '\\' && source[index + 1] === '|') {
      cell += '|'
      index += 1
    } else if (char === '`') {
      inCode = !inCode
      cell += char
    } else if (char === '|' && !inCode) {
      cells.push(cell.trim())
      cell = ''
    } else {
      cell += char
    }
  }
  cells.push(cell.trim())
  if (source.startsWith('|')) cells.shift()
  if (source.endsWith('|')) cells.pop()
  return cells
}

export function safeLinkURL(value) {
  const url = String(value || '').trim().toLowerCase()
  return url.startsWith('http://') || url.startsWith('https://') || url.startsWith('/api/open/images/')
}

export function escapeHTML(value) {
  return String(value || '')
    .replace(/&/g, '&amp;')
    .replace(/</g, '&lt;')
    .replace(/>/g, '&gt;')
    .replace(/"/g, '&quot;')
    .replace(/'/g, '&#39;')
}

export function escapeAttribute(value) {
  return escapeHTML(value).replace(/`/g, '&#96;')
}

function renderMarkdownSegment(source, allowLinks) {
  const html = []
  let plainStart = 0
  let index = 0

  const flushPlain = (end) => {
    if (end > plainStart) html.push(escapeHTML(source.slice(plainStart, end)))
  }

  while (index < source.length) {
    const markdownImage = source[index] === '!' ? parseMarkdownImage(source, index) : null
    if (markdownImage) {
      flushPlain(index)
      if (safeLinkURL(markdownImage.href)) {
        html.push(`<img src="${escapeAttribute(markdownImage.href)}" alt="${escapeAttribute(markdownImage.alt)}" loading="lazy">`)
      } else {
        html.push(escapeHTML(markdownImage.raw))
      }
      index = markdownImage.end
      plainStart = index
      continue
    }

    const markdownLink = source[index] === '[' ? parseMarkdownLink(source, index) : null
    if (markdownLink) {
      flushPlain(index)
      if (safeLinkURL(markdownLink.href)) {
        html.push(`<a href="${escapeAttribute(markdownLink.href)}" target="_blank" rel="noopener noreferrer">${renderMarkdownSegment(markdownLink.text, false)}</a>`)
      } else {
        html.push(escapeHTML(markdownLink.raw))
      }
      index = markdownLink.end
      plainStart = index
      continue
    }

    const markdownToken = parseMarkdownToken(source, index)
    if (markdownToken) {
      flushPlain(index)
      const content = markdownToken.type === 'code'
        ? (allowLinks ? linkifyText(markdownToken.text, escapeHTML) : escapeHTML(markdownToken.text))
        : renderMarkdownSegment(markdownToken.text, allowLinks)
      html.push(`<${markdownToken.type}>${content}</${markdownToken.type}>`)
      index = markdownToken.end
      plainStart = index
      continue
    }

    const url = allowLinks ? matchURLAt(source, index) : ''
    if (url) {
      flushPlain(index)
      html.push(createLink(url, url))
      index += url.length
      plainStart = index
      continue
    }
    index += 1
  }

  flushPlain(source.length)
  return html.join('')
}

function parseMarkdownLink(source, start) {
  const labelEnd = source.indexOf('](', start + 1)
  if (labelEnd < 0) return null

  const hrefStart = labelEnd + 2
  let depth = 0
  for (let index = hrefStart; index < source.length; index += 1) {
    const char = source[index]
    if (/\s/.test(char)) return null
    if (char === '(') {
      depth += 1
    } else if (char === ')') {
      if (depth > 0) {
        depth -= 1
      } else {
        const end = index + 1
        return {
          text: source.slice(start + 1, labelEnd),
          href: source.slice(hrefStart, index),
          raw: source.slice(start, end),
          end
        }
      }
    }
  }
  return null
}

function parseMarkdownImage(source, start) {
  const link = parseMarkdownLink(source, start + 1)
  if (!link || source[start] !== '!' || link.end <= start + 1) return null
  return { ...link, alt: link.text, raw: source.slice(start, link.end) }
}

function parseMarkdownToken(source, start) {
  const tokens = [
    { marker: '`', type: 'code' },
    { marker: '**', type: 'strong' },
    { marker: '__', type: 'strong' },
    { marker: '~~', type: 'del' },
    { marker: '*', type: 'em' },
    { marker: '_', type: 'em' }
  ]
  for (const token of tokens) {
    if (!source.startsWith(token.marker, start)) continue
    const contentStart = start + token.marker.length
    const contentEnd = source.indexOf(token.marker, contentStart)
    if (contentEnd <= contentStart) return null
    return {
      type: token.type,
      text: source.slice(contentStart, contentEnd),
      end: contentEnd + token.marker.length
    }
  }
  return null
}

function linkifyText(value, formatPlainText) {
  const source = String(value || '')
  const html = []
  let lastIndex = 0

  webURLPattern.lastIndex = 0
  for (const match of source.matchAll(webURLPattern)) {
    const url = match[0]
    html.push(formatPlainText(source.slice(lastIndex, match.index)))
    html.push(createLink(url, url))
    lastIndex = match.index + url.length
  }
  html.push(formatPlainText(source.slice(lastIndex)))
  return html.join('')
}

function matchURLAt(source, index) {
  webURLPattern.lastIndex = index
  const match = webURLPattern.exec(source)
  return match?.index === index ? match[0] : ''
}

function createLink(href, text) {
  const target = /^https?:\/\//i.test(href) ? href : `https://${href}`
  return `<a href="${escapeAttribute(target)}" target="_blank" rel="noopener noreferrer">${escapeHTML(text)}</a>`
}
