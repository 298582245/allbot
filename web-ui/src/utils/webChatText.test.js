import assert from 'node:assert/strict'
import test from 'node:test'

import { formatMarkdownInline, formatTextLinks, renderMarkdown } from './webChatText.js'

test('formatTextLinks converts every complete URL', () => {
  const first = 'https://example.com/path?a=1&b=2'
  const second = 'http://sub.example.org/#section'
  const actual = formatTextLinks(`入口 ${first}\n备用 ${second}`)

  assert.equal(actual, `入口 <a href="https://example.com/path?a=1&amp;b=2" target="_blank" rel="noopener noreferrer">https://example.com/path?a=1&amp;b=2</a>\n备用 <a href="http://sub.example.org/#section" target="_blank" rel="noopener noreferrer">http://sub.example.org/#section</a>`)
})

test('formatTextLinks stops at configured delimiters', () => {
  const actual = formatTextLinks(`https://example.com/a,b。后续 <https://second.example.com/q> "https://third.example.com"`)

  assert.match(actual, /href="https:\/\/example\.com\/a,b"/)
  assert.match(actual, /<\/a>。后续/)
  assert.match(actual, /&lt;<a href="https:\/\/second\.example\.com\/q"[^>]*>https:\/\/second\.example\.com\/q<\/a>&gt;/)
  assert.match(actual, /&quot;<a href="https:\/\/third\.example\.com"[^>]*>https:\/\/third\.example\.com<\/a>&quot;/)
})

test('formatTextLinks stops before Chinese punctuation after URL', () => {
  const actual = formatTextLinks('中转余额1＄(福利)，使用地址：https://i.wqwlkj.cn/，有问题联系qq298582245')

  assert.equal(actual, '中转余额1＄(福利)，使用地址：<a href="https://i.wqwlkj.cn/" target="_blank" rel="noopener noreferrer">https://i.wqwlkj.cn/</a>，有问题联系qq298582245')
})

test('formatTextLinks stops HTTP URL at a recognized domain suffix', () => {
  const actual = formatTextLinks('https://i.wqwlkj.cn有问题联系qq298582245')

  assert.equal(actual, '<a href="https://i.wqwlkj.cn" target="_blank" rel="noopener noreferrer">https://i.wqwlkj.cn</a>有问题联系qq298582245')
})

test('formatTextLinks recognizes bare domains with common suffixes', () => {
  const actual = formatTextLinks('入口i.wqwlkj.cn，备用 example.com/path?a=1，邮箱 user@example.com')

  assert.equal(actual, '入口<a href="https://i.wqwlkj.cn" target="_blank" rel="noopener noreferrer">i.wqwlkj.cn</a>，备用 <a href="https://example.com/path?a=1" target="_blank" rel="noopener noreferrer">example.com/path?a=1</a>，邮箱 user@example.com')
})

test('formatTextLinks escapes non-link HTML', () => {
  const actual = formatTextLinks(`<script>alert('x')</script> https://example.com/?a=1&b=2`)

  assert.doesNotMatch(actual, /<script>/)
  assert.match(actual, /&lt;script&gt;alert\(&#39;x&#39;\)&lt;\/script&gt;/)
  assert.match(actual, /href="https:\/\/example\.com\/\?a=1&amp;b=2"/)
})

test('formatMarkdownInline supports explicit and automatic links together', () => {
  const actual = formatMarkdownInline('文档 [官网](https://example.com/docs) 镜像 https://mirror.example.com/a')

  assert.equal(actual, '文档 <a href="https://example.com/docs" target="_blank" rel="noopener noreferrer">官网</a> 镜像 <a href="https://mirror.example.com/a" target="_blank" rel="noopener noreferrer">https://mirror.example.com/a</a>')
})

test('formatMarkdownInline does not create nested anchors', () => {
  const actual = formatMarkdownInline('[https://example.com](https://example.org)')
  const codeLabel = formatMarkdownInline('[`https://label.example`](https://target.example)')

  assert.equal(actual, '<a href="https://example.org" target="_blank" rel="noopener noreferrer">https://example.com</a>')
  assert.equal((actual.match(/<a /g) || []).length, 1)
  assert.equal(codeLabel, '<a href="https://target.example" target="_blank" rel="noopener noreferrer"><code>https://label.example</code></a>')
  assert.equal((codeLabel.match(/<a /g) || []).length, 1)
})

test('formatMarkdownInline preserves markup around automatic links', () => {
  const actual = formatMarkdownInline('`https://code.example.com` **https://strong.example.com** *https://em.example.com*')

  assert.match(actual, /^<code><a href="https:\/\/code\.example\.com"/)
  assert.match(actual, /<strong><a href="https:\/\/strong\.example\.com"/)
  assert.match(actual, /<em><a href="https:\/\/em\.example\.com"/)
  assert.doesNotMatch(actual, /href="[^"]*[\*`]"/)
})

test('formatMarkdownInline preserves balanced parentheses in explicit links', () => {
  const actual = formatMarkdownInline('[示例](https://example.com/a_(b))')

  assert.equal(actual, '<a href="https://example.com/a_(b)" target="_blank" rel="noopener noreferrer">示例</a>')
})

test('renderMarkdown renders aligned tables and formats cell markdown', () => {
  const actual = renderMarkdown('| Name | Count |\n| :--- | ---: |\n| **Alpha** | 3 |')

  assert.equal(actual, '<div class="markdown-table-wrap"><table class="markdown-table"><thead><tr><th class="markdown-align-left">Name</th><th class="markdown-align-right">Count</th></tr></thead><tbody><tr><td class="markdown-align-left"><strong>Alpha</strong></td><td class="markdown-align-right">3</td></tr></tbody></table></div>')
})

test('renderMarkdown keeps escaped and code-span pipes inside table cells', () => {
  const actual = renderMarkdown('| Text | Value |\n| --- | --- |\n| a\\|b | `x|y` |')

  assert.match(actual, /<td class="markdown-align-left">a\|b<\/td>/)
  assert.match(actual, /<td class="markdown-align-left"><code>x\|y<\/code><\/td>/)
})

test('renderMarkdown keeps table-like lines inside fenced code blocks', () => {
  const actual = renderMarkdown('```text\n| A | B |\n| --- | --- |\n```')

  assert.match(actual, /<code data-lang="text">\| A \| B \|\n\| --- \| --- \|<\/code>/)
  assert.doesNotMatch(actual, /<table/)
})

test('renderMarkdown renders unordered, ordered, nested and task lists', () => {
  const actual = renderMarkdown('- one\n  - nested\n- two\n+ three\n\n1. first\n2. second\n\n- [x] done\n- [ ] todo')

  assert.match(actual, /<ul><li>one<ul><li>nested<\/li><\/ul><\/li><li>two<\/li><li>three<\/li><\/ul>/)
  assert.match(actual, /<ol><li>first<\/li><li>second<\/li><\/ol>/)
  assert.match(actual, /<li class="markdown-task"><input type="checkbox" disabled checked> done/)
  assert.match(actual, /<li class="markdown-task"><input type="checkbox" disabled> todo/)
  assert.match(renderMarkdown('-'), /<ul><li><\/li><\/ul>/)
})

test('renderMarkdown renders quotes, horizontal rules, images and strikethrough', () => {
  const actual = renderMarkdown('> quote\n\n---\n\n![alt](https://example.com/a.png) ~~old~~')

  assert.match(actual, /<blockquote><p>quote<\/p><\/blockquote>/)
  assert.match(actual, /<hr>/)
  assert.match(actual, /<img src="https:\/\/example.com\/a.png" alt="alt" loading="lazy">/)
  assert.match(actual, /<del>old<\/del>/)
})

test('formatMarkdownInline supports underscore emphasis', () => {
  assert.equal(formatMarkdownInline('__strong__ and _emphasis_'), '<strong>strong</strong> and <em>emphasis</em>')
})

test('formatMarkdownInline escapes HTML in explicit link text', () => {
  const actual = formatMarkdownInline('[<img src=x onerror=alert(1)>](https://example.com)')

  assert.doesNotMatch(actual, /<img/)
  assert.match(actual, /&lt;img src=x onerror=alert\(1\)&gt;/)
})
