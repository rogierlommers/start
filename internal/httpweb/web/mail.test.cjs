const { test } = require('node:test')
const assert = require('node:assert/strict')
const fs = require('node:fs')

const html = fs.readFileSync(`${__dirname}/index.html`, 'utf8')
const source = html.slice(html.indexOf('function initMailForm()'), html.indexOf('// ── Storage', html.indexOf('function initMailForm()')))
const escapeSource = html.slice(html.indexOf('function escHtml(s)'), html.indexOf('// ── Tabs'))

function setup(apiFetch = async () => {}) {
  const elements = {}
  for (const id of ['mail-form', 'mail-files', 'mail-drop-zone', 'mail-attachments', 'mail-files-status', 'mail-status', 'mail-send', 'mail-body']) {
    const classes = new Set()
    elements[id] = {
      value: '', innerHTML: '', textContent: '', disabled: false, events: {},
      addEventListener(event, callback) { this.events[event] = callback },
      focus() { this.focused = true },
      classList: { toggle(name, active) { active ? classes.add(name) : classes.delete(name) }, contains(name) { return classes.has(name) } },
      querySelectorAll() { return [] },
    }
  }
  const recipient = { value: 'private', disabled: false }
  const form = elements['mail-form']
  form.elements = [...Object.values(elements).filter(e => e !== form), recipient]
  form.querySelector = () => recipient
  form.reset = () => { elements['mail-body'].value = ''; recipient.value = 'private' }
  class TestFormData {
    constructor() { this.entries = [] }
    append(...entry) { this.entries.push(entry) }
  }
  new Function('document', 'apiFetch', 'toast', 'fmt', 'FormData', `${escapeSource}; ${source}`)(
    { getElementById: id => elements[id] }, apiFetch, () => {}, size => `${size} B`, TestFormData,
  )
  return {
    elements, recipient,
    pick(files) { elements['mail-files'].files = files; elements['mail-files'].events.change() },
    drop(files) {
      let prevented = false
      elements['mail-drop-zone'].events.drop({ preventDefault() { prevented = true }, dataTransfer: { types: ['Files'], files } })
      assert.equal(prevented, true)
    },
    submit() { return form.events.submit({ preventDefault() {} }) },
  }
}

function file(name, size = 10) { return { name, size, lastModified: 123 } }

test('picker and drop add files to one list, skip duplicates, and remove individual files', async () => {
  let sent
  const ui = setup(async (_, options) => { sent = options.body.entries })
  ui.pick([file('one.txt')])
  ui.drop([file('one.txt'), file('two.txt')])
  assert.equal(ui.elements['mail-files'].value, '')
  assert.equal(ui.elements['mail-files-status'].textContent, '2 attachments selected.')
  ui.elements['mail-attachments'].events.click({ target: { closest: () => ({ dataset: { remove: '0' } }) } })
  assert.equal(ui.elements['mail-files-status'].textContent, '1 attachment selected.')
  assert.equal(ui.elements['mail-files'].focused, true)
  ui.elements['mail-body'].value = 'Message'
  await ui.submit()
  assert.deepEqual(sent.filter(([key]) => key === 'attachments').map(([, value]) => value.name), ['two.txt'])
})

test('file names are escaped and oversized files are rejected without losing valid files', () => {
  const ui = setup()
  ui.drop([file('<img src=x onerror=alert(1)>".txt'), file('large.txt', 10 * 1024 * 1024 + 1), file('boundary.txt', 10 * 1024 * 1024)])
  assert.match(ui.elements['mail-attachments'].innerHTML, /&lt;img src=x/)
  assert.doesNotMatch(ui.elements['mail-attachments'].innerHTML, /<img|large\.txt/)
  assert.match(ui.elements['mail-status'].textContent, /Not added \(over 10 MB\): large.txt/)
  assert.equal(ui.elements['mail-files-status'].textContent, '2 attachments selected.')
})

test('recipient is explicit, successful sends clear draft and return to private', async () => {
  let sent
  const ui = setup(async (path, options) => { assert.equal(path, '/api/mail/send'); sent = options.body.entries })
  ui.recipient.value = 'work'
  ui.elements['mail-body'].value = 'w retain prefix'
  ui.pick([file('note.txt')])
  await ui.submit()
  assert.deepEqual(sent.slice(0, 2), [['body', 'w retain prefix'], ['recipient', 'work']])
  assert.equal(ui.recipient.value, 'private')
  assert.equal(ui.elements['mail-body'].value, '')
  assert.equal(ui.elements['mail-files-status'].textContent, 'No attachments selected.')
  assert.equal(ui.elements['mail-status'].textContent, 'Mail queued for work email.')
  assert.equal(ui.elements['mail-send'].disabled, false)
})

test('pending sends lock editing and duplicate submits; errors retain the draft for retry', async () => {
  let reject
  let requests = 0
  const ui = setup(() => { requests++; return new Promise((_, fail) => { reject = fail }) })
  ui.elements['mail-body'].value = 'Keep this message'
  ui.recipient.value = 'work'
  ui.pick([file('note.txt')])
  const sending = ui.submit()
  assert.equal(ui.elements['mail-send'].disabled, true)
  assert.equal(ui.recipient.disabled, true)
  ui.drop([file('ignored.txt')])
  await ui.submit()
  assert.equal(requests, 1)
  reject(new Error('Queue full'))
  await sending
  assert.equal(ui.elements['mail-body'].value, 'Keep this message')
  assert.equal(ui.recipient.value, 'work')
  assert.equal(ui.elements['mail-files-status'].textContent, '1 attachment selected.')
  assert.equal(ui.elements['mail-status'].textContent, 'Queue full')
  assert.equal(ui.elements['mail-send'].disabled, false)
})

test('blank messages are not sent and non-file drags are not intercepted', async () => {
  let requests = 0
  const ui = setup(async () => { requests++ })
  ui.elements['mail-body'].value = '  '
  await ui.submit()
  assert.equal(requests, 0)
  assert.equal(ui.elements['mail-body'].focused, true)
  for (const type of ['dragenter', 'dragover', 'dragleave', 'drop']) {
    ui.elements['mail-drop-zone'].events[type]({ dataTransfer: { types: ['text/plain'] }, preventDefault() { assert.fail('non-file drag intercepted') } })
  }
})

test('drag feedback survives entering children and is cleared on leave or drop', () => {
  const ui = setup()
  const zone = ui.elements['mail-drop-zone']
  const event = { dataTransfer: { types: ['Files'], files: [] }, preventDefault() {} }
  zone.events.dragenter(event)
  zone.events.dragenter(event)
  zone.events.dragleave(event)
  assert.equal(zone.classList.contains('bg-amber-50'), true)
  zone.events.dragleave(event)
  assert.equal(zone.classList.contains('bg-amber-50'), false)
  zone.events.dragenter(event)
  zone.events.drop(event)
  assert.equal(zone.classList.contains('bg-amber-50'), false)
})
