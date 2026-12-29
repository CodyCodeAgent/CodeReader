import { readerRequest } from './request'
import { setupComments } from './comments'
import { gotoLine, openSearchPanel } from '@codemirror/search'
import {
  createElement,
  Layers,
  Copy,
  MessagesSquare,
  MessageSquarePlus,
  Workflow,
  History,
  ChevronDown,
  ChevronUp,
  Columns2,
  Rows2,
  ChevronsUpDown,
  Search,
  Keyboard,
  Moon,
  Sun,
  Files,
  GitBranch,
  PanelLeft,
  PanelRight,
  RefreshCw,
  Book,
  ArrowLeft,
  ArrowRight,
  CornerDownRight,
  TextSearch,
  Link2,
  ListTree,
  LockKeyhole,
  FolderClosed,
  FolderOpen,
  FoldVertical,
  UnfoldVertical,
  FileText,
  ChevronRight,
  X,
  Braces,
  SquareFunction,
  FileCode,
  Check,
  FileDiff,
  ListFilter,
} from 'lucide'
import { newWorkspace } from './workspaces'
import { drawChanges, type Review } from './changes'
import { patchIndex, sourceLine, workingLine } from './patch'
import { identifier, Reader } from './editor'
import { SplitDiff, type Pair } from './split'
import './style.css'

const icons = {
  layers: Layers,
  copy: Copy,
  comments: MessagesSquare,
  comment: MessageSquarePlus,
  recent: History,
  calls: Workflow,
  down: ChevronDown,
  up: ChevronUp,
  split: Columns2,
  unified: Rows2,
  swap: ChevronsUpDown,
  search: Search,
  keyboard: Keyboard,
  moon: Moon,
  sun: Sun,
  files: Files,
  branch: GitBranch,
  left: PanelLeft,
  right: PanelRight,
  refresh: RefreshCw,
  repo: Book,
  back: ArrowLeft,
  next: ArrowRight,
  jump: CornerDownRight,
  refs: TextSearch,
  link: Link2,
  list: ListTree,
  lock: LockKeyhole,
  folder: FolderClosed,
  opened: FolderOpen,
  collapseAll: FoldVertical,
  expandAll: UnfoldVertical,
  file: FileText,
  chevron: ChevronRight,
  x: X,
  type: Braces,
  func: SquareFunction,
  code: FileCode,
  check: Check,
  diff: FileDiff,
  filter: ListFilter,
}
type Icon = keyof typeof icons
const icon = (name: Icon) => createElement(icons[name], { width: '16', height: '16', 'stroke-width': '1.8' })
const $ = (s: string) => document.querySelector<HTMLElement>(s)!
const button = (s: string) => $(s) as HTMLButtonElement
function el<K extends keyof HTMLElementTagNameMap>(tag: K, cls = '', text = '') {
  const node = document.createElement(tag)
  node.className = cls
  node.textContent = text
  return node
}
function action(cls: string, title: string, fn: () => void, ...children: (Node | string)[]) {
  const btn = el('button', cls)
  btn.title = title
  btn.append(...children)
  btn.onclick = fn
  return btn
}
function note(text: string) {
  return el('p', 'note', text)
}
let timer = 0
function toast(msg: string) {
  $('#message').hidden = false
  $('#message').textContent = msg
  clearTimeout(timer)
  timer = window.setTimeout(() => ($('#message').hidden = true), 3000)
}
const mac = /Mac|iPhone|iPad/.test(navigator.platform)
const backKeys = mac ? '⌘ ← / ⌘ [ / ⌥ ←' : 'Alt ←'
const nextKeys = mac ? '⌘ → / ⌘ ] / ⌥ →' : 'Alt →'
button('#back').title = `后退 (${backKeys})`
button('#next').title = `前进 (${nextKeys})`
document
  .querySelectorAll<HTMLElement>('[data-icon]')
  .forEach((i) => i.replaceWith(icon(i.dataset.icon as Icon)))
document
  .querySelectorAll<HTMLButtonElement>('button[title]')
  .forEach((b) => b.setAttribute('aria-label', b.title))
interface Repo {
  Name: string
  Git: boolean
}
interface Entry {
  Name: string
  Dir: boolean
}
interface Sym {
  Column?: number
  Name: string
  Receiver: string
  Kind: string
  Line: number
}
interface Hit extends Sym {
  Dep?: string
  Repo: string
  Path: string
  Text: string
}
interface Page {
  dep?: string
  repo: string
  path: string
  diff: boolean
  base?: string
  at?: string
  line: number
}
type Params = Record<string, string>
const empty = (): Page => ({ repo: '', path: '', diff: false, line: 1 })
const locationParams = new URLSearchParams(location.search)
let ws = locationParams.get('ws') || ''
let worktree = locationParams.get('worktree') || ''
let worktrees: string[] | null = null
function contextParams(): Params {
  return worktree ? { ws, worktree } : { ws }
}
function openWorkspace(name: string, checkout = '') {
  const params = new URLSearchParams({ ws: name })
  if (checkout) params.set('worktree', checkout)
  location.assign('?' + params)
}
const createWorkspace = newWorkspace(openWorkspace)
let current = empty(),
  tabs: Page[] = [],
  repos: Repo[] = [],
  outline: Sym[] = []
let side = 'files',
  sequence = 0,
  sideSeq = 0
// Each workspace visit starts a separate sequence of browser entries.
// Keep only the last index in this tab so reloading after Back retains Forward.
const stack = history.state?.stack ?? performance.timeOrigin
const stackKey = 'code-reader.history.' + stack
let historyEnd = history.state?.n || 0
try {
  historyEnd = Math.max(historyEnd, Number(sessionStorage.getItem(stackKey)) || 0)
} catch {}
const status = $('#position')
let split: SplitDiff | undefined
type DiffDocument = { Source: string; Pair?: Pair; Base: string; Branch: string }
let fileBranch = ''
let diffDoc: DiffDocument | undefined
const layoutKey = 'code-reader.diffLayout'
const wantsSplit = () =>
  localStorage.getItem(layoutKey) === 'split' ||
  (!localStorage.getItem(layoutKey) && matchMedia('(min-width: 1000px)').matches)
function moved(line: number, col: number, at?: string) {
  current.line = line
  current.at = at
  scheduleSave()
  const prefix = at ? (at[0] === 'a' ? '左 · ' : '右 · ') : ''
  status.textContent = prefix + `行 ${at ? at.slice(1) : line}，列 ${col}`
  const index = outline.findLastIndex((s) => s.Line <= line)
  if (current.diff) $('#chunkNumber').textContent = `${Math.max(index + 1, 1)} / ${outline.length}`
  if (index >= 0 && (index < outlineStart || index >= outlineStart + pageSize)) drawOutline(index)
  const active = index < 0 ? null : $('#symbols').children[index - outlineStart + (outlineStart ? 1 : 0)]
  if (active?.classList.contains('active')) return
  $('#symbols .active')?.classList.remove('active')
  if (active) {
    active.classList.add('active')
    active.scrollIntoView({ block: 'nearest' })
  }
}
const reader = new Reader($('#editor'), moved, () => lookup('definition'))
const short = (p: string) => p.split('/').pop() || p
const suffix = (p: string) => p.split('.').pop()?.toLowerCase() || ''
const same = (a: Page, b: Page) =>
  a.path === b.path && a.dep === b.dep && a.repo === b.repo && a.diff === b.diff && a.base === b.base
function fileIcon(path: string) {
  const ext = suffix(path)
  if (ext === 'go') return el('span', 'go', 'Go')
  if (['js', 'ts', 'py', 'sql'].includes(ext)) return el('span', 'ext', ext.toUpperCase())
  return icon(['mod', 'json', 'yaml', 'thrift', 'proto'].includes(ext) ? 'code' : 'file')
}
async function api<T>(route: string, data: Params = {}, signal?: AbortSignal): Promise<T> {
  const params = new URLSearchParams({ ...contextParams(), repo: current.repo, ...data })
  const r = await readerRequest('./api/' + route + '?' + params, { headers: { 'X-Reader': '1' }, signal })
  if (!r.ok) throw new Error((await r.text()).trim())
  return r.json()
}
function url(p: Page, context = contextParams()) {
  const u = new URL(location.href)
  u.search = new URLSearchParams({
    ...context,
    repo: p.repo,
    path: p.path,
    ...(p.dep ? { dep: p.dep } : {}),
    line: String(p.line),
    ...(p.diff && p.at ? { at: p.at } : {}),
    ...(p.base !== undefined ? { diff: 'branch', base: p.base } : p.diff ? { diff: '1' } : {}),
  }).toString()
  return u.href
}
// Store a reading position only after the document actually loaded.
// Keep this opt-in on the landing page so stale paths never auto-open.
const recentKey = 'code-reader.recent.v1'
interface Recent extends Page {
  ws: string
  worktree: string
}
let loaded: Page | undefined,
  saveTimer = 0
function recents(): Recent[] {
  try {
    const list = JSON.parse(localStorage.getItem(recentKey) || '[]')
    return Array.isArray(list)
      ? list.filter(
          (r) =>
            r &&
            typeof r.ws === 'string' &&
            typeof r.path === 'string' &&
            typeof r.repo === 'string' &&
            Number.isInteger(r.line),
        )
      : []
  } catch {
    return []
  }
}
function readingPage() {
  if (loaded !== current) return current
  const position = split?.readingPosition() ?? { line: reader.readingLine(current.line) }
  return { ...current, ...position }
}
function saveReading() {
  clearTimeout(saveTimer)
  if (!loaded || loaded !== current || !current.path) return
  const entry = { ...readingPage(), ws, worktree }
  const keep = recents().filter((r) => r.ws !== ws || r.worktree !== worktree || !same(entry, r))
  try {
    localStorage.setItem(recentKey, JSON.stringify([entry, ...keep.slice(0, 19)]))
  } catch {}
}
function scheduleSave() {
  clearTimeout(saveTimer)
  saveTimer = window.setTimeout(saveReading, 300)
}
reader.view.scrollDOM.addEventListener('scroll', scheduleSave, { passive: true })
window.addEventListener('pagehide', saveReading)
function showRecent(spaces: Workspace[]) {
  const host = $('#resume')
  host.hidden = true
  host.replaceChildren()
  const last = recents().find((r) => spaces.some((s) => s.Name === r.ws))
  if (!last || !picking() || input.value.trim()) return
  const title = short(last.path) + (last.diff ? ' · Diff' : '')
  const desc = [last.ws, last.worktree, last.dep || last.repo].filter(Boolean).join(' / ')
  const link = action(
    'continue',
    last.path,
    () => location.assign(url(last, { ws: last.ws, worktree: last.worktree })),
    icon('recent'),
    el('span', 'label', title),
    el('small', '', 'L' + (last.at?.slice(1) || last.line)),
  )
  link.append(el('span', 'label', desc))
  const clear = action(
    'forget',
    '清除本机阅读记录',
    () => {
      try {
        localStorage.removeItem(recentKey)
      } catch {}
      host.hidden = true
    },
    '清除记录',
  )
  const caption = el('div', 'resume-title', '继续阅读')
  caption.append(clear)
  host.append(caption, link)
  host.hidden = false
}
function recordPosition(push: boolean) {
  const destination = url(current)
  const n = history.state?.n || 0
  if (push && destination !== location.href) {
    history.pushState({ n: n + 1, stack }, '', destination)
    historyEnd = n + 1
    try {
      sessionStorage.setItem(stackKey, String(historyEnd))
    } catch {}
  } else if (destination !== location.href || history.state?.stack !== stack) {
    history.replaceState({ n, stack }, '', destination)
  }
  button('#back').disabled = !history.state?.n
  button('#next').disabled = !(history.state?.n < historyEnd)
}
function remember(page = current) {
  if (!page.repo) return
  const position = url(page)
  if (position !== location.href) history.replaceState(history.state, '', position)
}
function jumpToLine(line: number) {
  if (loaded !== current) return
  remember(readingPage())
  if (split) split.goto(line)
  else reader.goto(line)
  recordPosition(true)
}
// Record explicit clicks after CodeMirror has updated the selection. Scrolling,
// selecting text and modifier-clicks used to follow definitions are separate.
$('#editor').addEventListener('click', (e) => {
  if (loaded !== current || e.button !== 0 || e.ctrlKey || e.metaKey || e.shiftKey || e.altKey) return
  if (!(e.target instanceof Element) || !e.target.closest('.cm-line')) return
  const view = split?.view ?? reader.view
  if (view.state.selection.main.empty) recordPosition(true)
})
function renderTabs() {
  const host = $('#tabs')
  host.replaceChildren()
  for (const tab of tabs) {
    const active = same(tab, current),
      name = short(tab.path)
    const wrap = el('div', 'tab' + (active ? ' active' : ''))
    wrap.append(
      action(
        'open',
        (tab.dep || tab.repo) + '/' + tab.path + (tab.base ? ' · 对比 ' + tab.base : ''),
        () => load(tab),
        tab.diff ? icon('diff') : fileIcon(name),
        name +
          (tab.dep ? ' · ' + short(tab.dep) : tab.base !== undefined ? ' · 分支' : tab.diff ? ' · 本地' : ''),
      ),
      action(
        'close',
        '关闭 ' + name,
        () => {
          tabs = tabs.filter((t) => !same(t, tab))
          if (active) load(tabs.at(-1) ?? { ...empty(), repo: tab.repo })
          else renderTabs()
        },
        icon('x'),
      ),
    )
    host.append(wrap)
  }
  $('#tabs .active')?.scrollIntoView({ block: 'nearest', inline: 'nearest' })
}
// A single generated Go file can contain tens of thousands of declarations.
// Keep the active page in the DOM, leaving the full index available for jumps.
const pageSize = 250
let outlineStart = 0
function drawOutline(focus = outline.findLastIndex((s) => s.Line <= current.line)) {
  outlineStart = Math.floor(Math.max(0, focus) / pageSize) * pageSize
  const host = $('#symbols')
  host.replaceChildren()
  $('#outlineTitle').textContent = current.diff ? '改动区块' : '文件大纲'
  $('#outline small').textContent = String(outline.length)
  if (!outline.length) host.append(note(current.diff ? '正在查看改动' : '打开 Go 文件查看大纲'))
  function page(text: string, direction: number) {
    host.append(
      action(
        'symbol',
        text,
        () => {
          drawOutline(outlineStart + direction * pageSize)
          host.scrollTop = direction > 0 ? 0 : host.scrollHeight
        },
        icon(direction > 0 ? 'down' : 'up'),
        text,
      ),
    )
  }
  if (outlineStart) page('上一页', -1)
  for (const s of outline.slice(outlineStart, outlineStart + pageSize)) {
    const kind = s.Kind === 'diff' ? 'diff' : ['func', 'method'].includes(s.Kind) ? 'func' : 'type'
    const label = (s.Receiver ? s.Receiver + '.' : '') + s.Name
    host.append(
      action(
        'symbol ' + kind,
        label + ' · ' + s.Line,
        () => jumpToLine(s.Line),
        icon(kind),
        el('span', '', s.Name),
        el('small', '', kind === 'diff' ? '' : String(s.Line)),
      ),
    )
  }
  if (outlineStart + pageSize < outline.length) page('下一页', 1)
}
// Highlighting a file is independent of scrolling to it. Only explicit
// navigation may expand ancestors or move the file browser.
function markTree() {
  const tree = $('#tree')
  for (const b of tree.querySelectorAll<HTMLElement>('[data-file]')) {
    const match =
      !current.dep &&
      b.dataset.file === current.path &&
      (side === 'files' ||
        (current.diff &&
          b.dataset.repo === current.repo &&
          b.dataset.base ===
            (current.base === '' ? comparisons.get(current.repo)?.Base : current.base || '')))
    b.classList.toggle('active', match)
  }
}
const folders = new Map<string, () => Promise<void>>()
let navigation = 0
function stopReveal() {
  ++navigation
}
$('#tree').addEventListener('wheel', stopReveal)
$('#tree').addEventListener('pointerdown', stopReveal)
async function revealTree() {
  const id = ++navigation
  if (side === 'changes') {
    const active = $('#tree .change.active')
    if (!active) return
    for (
      let parent = active.closest('details');
      parent;
      parent = parent.parentElement?.closest('details') ?? null
    )
      parent.open = true
    active.scrollIntoView({ block: 'nearest' })
    return
  }
  if (!current.path || current.dep) return
  const parts = current.path.split('/')
  parts.pop()
  let dir = ''
  for (const part of parts) {
    dir = dir ? dir + '/' + part : part
    const expand = folders.get(dir)
    if (!expand) return
    await expand()
    if (id !== navigation) return
  }
  $('#tree .active')?.scrollIntoView({ block: 'nearest' })
}
function selection(path: string, diff = false, line = 1, repo = current.repo): Page {
  return { repo, path, diff, line }
}
function drawTree(host: HTMLElement, list: Entry[], prefix = '', depth = 0) {
  host.replaceChildren()
  if (!list.length) host.append(note('没有可显示的文件'))
  for (const item of list) {
    const p = prefix + item.Name
    const inner = el('div')
    let pending: Promise<void> | undefined
    const row = action(item.Dir ? 'folder' : 'leaf', p, () => {
      if (!item.Dir) return void load(selection(p))
      stopReveal()
      if (row.classList.contains('expanded')) setOpen(false)
      else void expand()
    })
    function setOpen(on: boolean) {
      row.classList.toggle('expanded', on)
      row.setAttribute('aria-expanded', String(on))
      row.firstElementChild!.replaceWith(icon(on ? 'down' : 'chevron'))
      row.children[1].replaceWith(icon(on ? 'opened' : 'folder'))
      inner.hidden = !on
    }
    async function expand() {
      if (!row.classList.contains('expanded')) setOpen(true)
      if (inner.childElementCount) return
      pending ??= api<{ Entries: Entry[] }>('tree', { path: p })
        .then((data) => {
          if (row.isConnected) drawTree(inner, data.Entries, p + '/', depth + 1)
        })
        .catch((e) => {
          if (row.isConnected) {
            setOpen(false)
            toast(String(e))
          }
        })
        .finally(() => {
          pending = undefined
        })
      await pending
    }
    if (item.Dir) folders.set(p, expand)
    row.style.setProperty('--depth', String(depth))
    if (item.Dir) row.append(icon('chevron'), icon('folder'))
    else {
      row.dataset.file = p
      row.append(fileIcon(p))
    }
    row.append(el('span', 'label', item.Name))
    host.append(row)
    if (item.Dir) host.append(inner)
  }
  markTree()
}
let reviewRequest: AbortController | undefined,
  wholeScope = false
const bases = new Map<string, string>()
const comparisons = new Map<string, Review>()
async function sidebar() {
  stopReveal()
  folders.clear()
  comparisons.clear()
  reviewRequest?.abort()
  const run = ++sideSeq
  const tree = $('#tree'),
    change = side === 'changes'
  $('#sideTitle').textContent = change ? '源代码改动' : '文件浏览'
  $('#changeActions').hidden = !change
  for (const name of ['files', 'changes']) $('#' + name).classList.toggle('active', name === side)
  tree.replaceChildren(note('正在读取…'))
  try {
    if (change) {
      const ac = (reviewRequest = new AbortController())
      const others = repos.filter((r) => r.Git && r.Name !== current.repo).map((r) => r.Name)
      await drawChanges(
        tree,
        {
          repo: current.repo,
          others,
          all: wholeScope && others.length > 0,
          bases,
          fetch: async (repo, base, signal) => {
            const data = await api<Review>('changes', { view: 'branch', repo, base }, signal)
            if (!signal.aborted) comparisons.set(repo, data)
            return data
          },
          targetChanged: (repo, base) => {
            comparisons.delete(repo)
            if (current.repo === repo && current.base !== undefined && base !== current.base) {
              void load({ ...current, base, line: 1, at: undefined })
            }
          },
          selectAll: (all) => {
            wholeScope = all
            void sidebar()
          },
          open: (repo, path, base) => load({ ...selection(path, true, 1, repo), base }),
          mark: (repo, reveal) => {
            if (repo !== current.repo) return
            markTree()
            if (reveal) void revealTree()
          },
        },
        ac.signal,
      )
      return
    }
    const { Entries, Branch } = await api<{ Entries: Entry[]; Branch: string }>('tree')
    if (run !== sideSeq) return
    drawTree(tree, Entries)
    $('#branch').replaceChildren(icon('branch'), Branch || current.repo)
    return Entries
  } catch (e) {
    if (run === sideSeq) tree.replaceChildren(note(String(e)))
  }
}
function setSide(next: string) {
  side = next
  document.body.classList.toggle('narrow', matchMedia('(max-width:760px)').matches)
  void sidebar().then(() => {
    if (side === 'files') void revealTree()
  })
}
function resetDiff() {
  split?.destroy()
  split = undefined
  diffDoc = undefined
  document.body.classList.remove('comparing', 'showChunks')
  $('#versions').hidden = $('#diffTools').hidden = true
}

function renderDiff(doc: DiffDocument) {
  const { line, at, path } = current
  resetDiff()
  diffDoc = doc
  const index = patchIndex(doc.Source)
  outline = index.changes.map(({ line, source }) => ({
    Name: '第 ' + source + ' 行',
    Kind: 'diff',
    Receiver: '',
    Line: line,
  }))
  drawOutline()
  const dual = wantsSplit() && !!doc.Pair
  const deleted = /^(\+\+\+ \/dev\/null|deleted file mode )/m.test(doc.Source)
  $('#diffTools').hidden = !outline.length
  button('#source').disabled = !outline.length || deleted
  button('#earlier').disabled = button('#later').disabled = outline.length < 2
  button('#unified').setAttribute('aria-pressed', String(!dual))
  button('#split').setAttribute('aria-pressed', String(dual))
  document.body.classList.toggle('comparing', dual)
  $('#versions').hidden = !dual
  if (dual && doc.Pair) {
    split = new SplitDiff($('#editor'), doc.Source, index, doc.Pair, suffix(path), moved, scheduleSave, () =>
      lookup('definition'),
    )
    split.goto(line, at)
  } else {
    reader.show(doc.Source, 'diff', line)
    if (wantsSplit() && outline.length) toast('完整文件不可用，已切换到单栏补丁')
  }
}

const refreshComments = setupComments(
  () => ({
    ws,
    worktree,
    repo: current.repo,
    path: current.path,
    branch: diffDoc?.Branch ?? fileBranch,
    singleRepo: repos.length === 1,
    view: current.diff ? (current.base !== undefined ? 'branch' : 'local') : 'source',
    base: diffDoc?.Base || '',
    split,
    patch: diffDoc?.Source,
    editor: reader.view,
    ready: current === loaded && !current.dep && !!current.path,
  }),
  (c) =>
    load({
      ...selection(c.path, c.view !== 'source', c.view === 'source' ? c.startLine : 1, c.repo),
      base: c.base,
      at: c.side ? c.side + c.startLine : undefined,
    }),
  toast,
)
function setLayout(layout: 'split' | 'unified') {
  if (!diffDoc || current !== loaded) return
  localStorage.setItem(layoutKey, layout)
  if (layout === 'split' && !diffDoc.Pair) {
    void load(current, 'restore')
  } else if ((layout === 'split') !== !!split) {
    renderDiff(diffDoc)
    refreshComments()
    remember()
  }
}

function stepChunk(by: number) {
  if (!diffDoc || !outline.length) return
  const index = Math.max(
    0,
    outline.findLastIndex((s) => s.Line <= current.line),
  )
  const target = (index + by + outline.length) % outline.length
  jumpToLine(outline[target].Line)
}

function showError(msg: string) {
  resetDiff()
  outline = []
  drawOutline()
  reader.show('', '', 1)
  $('#editor .note')?.remove()
  $('#editor').append(note(msg))
}
async function load(page: Page, op: 'push' | 'restore' | 'refresh' = 'push', pick = false) {
  cancel()
  stopReveal()
  if (modal.open) modal.close()
  if (matchMedia('(max-width:760px)').matches) document.body.classList.remove('narrow')
  // Revisit a position in the open document without reloading its contents
  // or discarding expanded diff context. Layout switches pass current itself.
  if (op === 'restore' && loaded === current && page !== current && same(page, current)) {
    if (split) split.goto(page.line, page.at)
    else reader.goto(page.line)
    recordPosition(false)
    return
  }
  if (op === 'push') remember(readingPage())
  saveReading()
  loaded = undefined
  refreshComments()
  resetDiff()
  const id = ++sequence
  const initial = repos.length === 0
  const previous = current
  if (initial || op === 'refresh') {
    try {
      const data = await api<{ Name: string; Worktree: string; Worktrees: string[] | null; Repos: Repo[] }>(
        'workspace',
        initial && !worktree ? { legacy: '1' } : {},
      )
      if (id !== sequence) return
      ws = data.Name
      worktree = data.Worktree
      worktrees = data.Worktrees
      repos = data.Repos
    } catch (e) {
      if (id === sequence) pickWorkspace(String(e))
      return
    }
  }
  const repo = repos.find((r) => r.Name === page.repo) ?? repos.find((r) => r.Git) ?? repos[0]
  document.body.classList.remove('picking')
  $('#space span').textContent = ws
  $('#space').title = '切换工作区 · ' + ws
  $('#scope').hidden = !worktrees
  $('#scope span').textContent = worktree || '基线 · services'
  $('#scope').title = worktree ? '需求 · ' + worktree : '切换基线或需求'
  for (const selector of ['#repo', '#changes', '#files', '#find', '#search', '#definition', '#refs', '#copy'])
    button(selector).disabled = !repo
  if (!repo) {
    reviewRequest?.abort()
    ++sideSeq
    stopReveal()
    current = empty()
    tabs = []
    renderTabs()
    $('#tree').replaceChildren(note('没有可用仓库'))
    button('#source').hidden = button('#calls').hidden = true
    $('#repo span').textContent = '暂无仓库'
    for (const selector of ['#branch', '#origin', '#crumb', '#language']) $(selector).replaceChildren()
    document.title = ws + ' · Code Reader'
    history.replaceState({}, '', '?' + new URLSearchParams(contextParams()))
    showError(worktrees ? '这里还没有可用仓库，请从顶部切换基线或需求' : '未发现可用仓库')
    return
  }
  const invalid = !!page.repo && page.repo !== repo.Name
  current = invalid ? selection('', false, 1, repo.Name) : { ...page, repo: repo.Name }
  const switched = initial || current.repo !== previous.repo || op === 'refresh'
  $('#repo span').textContent = repo.Name
  $('#repo').title = repo.Name
  $('#origin').textContent = repo.Git ? 'Git 仓库' : '本地目录'
  const changes = current.diff || (side === 'changes' && op === 'refresh')
  const newTarget =
    current.base !== undefined &&
    current.base !== (bases.get(repo.Name) || '') &&
    current.base !== comparisons.get(repo.Name)?.Base
  if (newTarget) bases.set(repo.Name, current.base || '')
  if (changes) {
    if (switched) {
      $('#branch').replaceChildren(icon('branch'), repo.Name)
      void api<{ Branch: string }>('tree')
        .then(({ Branch }) => {
          if (current.repo === repo.Name) $('#branch').replaceChildren(icon('branch'), Branch || repo.Name)
        })
        .catch(() => {})
    }
    if (side !== 'changes' || newTarget || op === 'refresh' || (switched && !wholeScope)) {
      side = 'changes'
      void sidebar()
    }
  } else if (switched || side !== 'files') {
    side = 'files'
    $('#branch').replaceChildren()
    const list = await sidebar()
    if (id !== sequence) return
    if (pick && !current.path && !invalid && list) {
      const paths = list.filter((f) => !f.Dir).map((f) => f.Name)
      current.path =
        ['handler.go', 'main.go', 'README.md', 'go.mod'].find((f) => paths.includes(f)) || paths[0] || ''
    }
  }
  recordPosition(op === 'push')
  const { path, diff, line } = current
  tabs = tabs.map((t) => (same(t, previous) ? previous : t))
  if (path && !tabs.some((t) => same(t, current))) tabs.push(current)
  markTree()
  void revealTree()
  renderTabs()
  const crumbs = $('#crumb')
  crumbs.replaceChildren()
  for (const part of [
    repo.Name,
    ...(current.dep ? ['Go 依赖', current.dep] : []),
    ...path.split('/').filter(Boolean),
  ]) {
    if (crumbs.childNodes.length) crumbs.append(icon('chevron'))
    crumbs.append(el('span', '', part))
  }
  if (diff)
    crumbs.append(
      el('span', 'badge', current.base !== undefined ? '对比 ' + (current.base || '默认分支') : '本地改动'),
    )
  crumbs.title = (current.dep || repo.Name) + '/' + path
  crumbs.scrollLeft = crumbs.scrollWidth
  document.title = (path ? short(path) + ' · ' : '') + repo.Name + ' · ' + (worktree || ws) + ' · Code Reader'
  const ext = diff ? 'diff' : suffix(path)
  $('#language').textContent = ext === 'go' ? 'Go' : ext.toUpperCase()
  button('#calls').hidden = ext !== 'go'
  button('#definition').hidden = diff && suffix(path) !== 'go'
  button('#refs').hidden = diff
  button('#source').hidden = !diff
  button('#source').disabled = true
  button('#definition').disabled = suffix(path) !== 'go'
  button('#refs').disabled = diff || !path
  if (!path) {
    showError(invalid ? '此仓库已移除，请重新选择仓库' : '选择左侧文件或按 Ctrl K 搜索')
    return
  }
  $('#editor .note')?.remove()
  try {
    const comparison = comparisons.get(current.repo)
    const revision = comparison?.MergeBase ? comparison.MergeBase + ':' + comparison.Head : ''
    if (diff) {
      const params: Params = { path }
      if (current.base !== undefined) Object.assign(params, { view: 'branch', base: current.base, revision })
      const doc = await api<DiffDocument>('diff', {
        ...params,
        format: 'document',
        split: wantsSplit() ? '1' : '0',
      })
      if (id !== sequence) return
      renderDiff(doc)
    } else {
      const doc = await api<{ Source: string; Outline: Sym[]; Origin?: string; Branch: string }>('file', {
        path,
        ...(current.dep ? { dep: current.dep } : {}),
      })
      if (id !== sequence) return
      if (doc.Origin) {
        $('#origin').textContent = 'Go 依赖'
        crumbs.append(el('span', 'badge', doc.Origin))
        crumbs.scrollLeft = crumbs.scrollWidth
      }
      fileBranch = doc.Branch
      outline = doc.Outline
      drawOutline()
      reader.show(doc.Source, ext, line)
    }
    loaded = current
    refreshComments()
    saveReading()
  } catch (e) {
    if (id === sequence) showError(String(e))
  }
}

type Mode =
  'calls' | 'space' | 'worktree' | 'repo' | 'file' | 'text' | 'symbol' | 'ref' | 'definition' | 'keys'
const titles: Record<Mode, string> = {
  space: '搜索工作区',
  worktree: '切换基线或需求',
  repo: '切换仓库',
  file: '文件',
  text: '全文',
  symbol: 'Go 符号',
  calls: '调用点',
  definition: '候选定义',
  ref: '同名引用',
  keys: '键盘快捷键',
}
const modal = document.querySelector('dialog')!,
  input = modal.querySelector('input')!,
  options = $('#options'),
  matches = $('#matches')
let mode: Mode = 'text',
  selected = 0,
  all = false,
  generated = false,
  skipTests = false,
  regex = false,
  exact = false,
  request: AbortController | undefined,
  delay = 0
let cursor = { line: 1, col: 0, side: '' }
function cancel() {
  request?.abort()
  $('#definition').removeAttribute('aria-busy')
  clearTimeout(delay)
}
function choose(i: number) {
  const nodes = matches.querySelectorAll('button')
  if (!nodes.length) return
  nodes[selected]?.classList.remove('selected')
  selected = (i + nodes.length) % nodes.length
  nodes[selected].classList.add('selected')
  nodes[selected].scrollIntoView({ block: 'nearest' })
}
function picking() {
  return document.body.classList.contains('picking')
}
function pickWorkspace(error = '') {
  if (document.body.classList.contains('needs-login')) return
  document.body.classList.add('picking')
  document.title = '选择工作区 · Code Reader'
  $('#pickerHead p').textContent = error || '浏览、搜索、跳转和改动对比都限定在所选工作区内。'
  popup('space')
}
interface Workspace {
  Name: string
  Path: string
  Layout: string
}
let spaces: Workspace[] | undefined
function popup(next: Mode, q = '') {
  if (next === 'space') spaces = undefined
  if (!repos.length && !['space', 'worktree', 'keys'].includes(next)) return
  if (picking() && next !== 'space') return
  mode = next
  input.value = q
  input.hidden = mode === 'keys'
  input.placeholder = ['space', 'worktree', 'repo'].includes(mode)
    ? titles[mode] + '…'
    : '搜索' + titles[mode] + '…'
  arrange()
  // A direct definition lookup only needs the dialog for choices or errors.
  if (next !== 'definition' || modal.open) {
    if (!modal.open) picking() ? modal.show() : modal.showModal()
    input.focus()
  }
  run()
}
function arrange() {
  options.replaceChildren()
  if (mode === 'space' || mode === 'worktree' || mode === 'repo' || mode === 'keys') {
    options.append(el('b', '', mode === 'space' ? '可用工作区' : titles[mode]))
    if (mode === 'space') options.append(action('new-space', '新建工作区', createWorkspace, '＋ 新建工作区'))
    return
  }
  const tabs: Mode[] = ['text', 'file', 'symbol', 'calls']
  if (mode === 'calls') tabs.push('ref')
  if (!tabs.includes(mode)) tabs.unshift(mode)
  for (const m of tabs)
    options.append(
      action('mode' + (m === mode ? ' on' : ''), titles[m], () => popup(m, input.value), titles[m]),
    )
  options.append(el('div', 'spacer'))
  function toggle(name: string, title: string, on: boolean, fn: () => void) {
    options.append(
      action(
        'toggle' + (on ? ' on' : ''),
        title,
        () => {
          fn()
          arrange()
          run()
          input.focus()
        },
        name,
      ),
    )
  }
  if (mode === 'text') {
    toggle('Aa', '区分大小写', exact, () => (exact = !exact))
    toggle('.*', '正则表达式', regex, () => (regex = !regex))
  }
  if (mode === 'calls') toggle('排除测试', '排除 Go 测试文件', skipTests, () => (skipTests = !skipTests))
  toggle('生成代码', '包含 Kitex 等生成文件', generated, () => (generated = !generated))
  if (mode !== 'definition') toggle(all ? '全部仓库' : '当前仓库', '切换检索范围', all, () => (all = !all))
}
function lookup(kind: 'definition' | 'ref' | 'calls') {
  if ((current.diff && kind !== 'definition') || !current.path || loaded !== current) return
  if (kind === 'calls' && suffix(current.path) !== 'go') {
    toast('调用点支持 Go 源码')
    return
  }
  const word = identifier(split?.view ?? reader.view)
  if (!word) {
    toast('请先点击代码中的标识符')
    return
  }
  if (kind === 'definition' && button('#definition').disabled) {
    toast('仅支持 Go 定义跳转')
    return
  }
  // Asking for a function's definition while already on its declaration
  // should show callers, even if there is only one (or no) call site.
  if (
    kind === 'definition' &&
    !current.diff &&
    outline.some(
      (s) =>
        s.Line === word.line &&
        s.Column === word.col &&
        s.Name === word.name &&
        (s.Kind === 'func' || s.Kind === 'method'),
    )
  ) {
    kind = 'calls'
  }
  cursor = { ...word, side: split?.selectedSide || '' }
  if (current.diff && !split && diffDoc) {
    // Unified patch lines have a one-byte prefix. Map the selected token
    // back to the original line before resolving the file's imports.
    const text = reader.view.state.doc.line(word.line).text
    if (!/^[ +\-]/.test(text) || /^(--- |\+\+\+ )/.test(text)) return
    const [side, line] = patchIndex(diffDoc.Source).location(word.line)
    cursor = { side, line, col: word.col - 1 }
  }
  popup(kind, word.name)
}
function row(title: string, desc: string, mark: Node, fn: () => void, tail = '') {
  const c = el('div', 'matchtext')
  const label = el('div', 'primary', title)
  const term = input.value
  const at = term ? title.toLowerCase().indexOf(term.toLowerCase()) : -1
  if (at >= 0)
    label.replaceChildren(
      title.slice(0, at),
      el('mark', '', title.slice(at, at + term.length)),
      title.slice(at + term.length),
    )
  c.append(label)
  if (desc) c.append(el('div', 'secondary', desc))
  const b = action(
    'result',
    title + '\n' + desc,
    () => {
      modal.close()
      fn()
    },
    mark,
    c,
  )
  if (tail) b.append(el('small', '', tail))
  matches.append(b)
}
async function run() {
  cancel()
  selected = 0
  const q = input.value.trim(),
    summary = $('#summary')
  matches.replaceChildren()
  summary.textContent = '↑ ↓ 选择　 Enter 打开'
  if (mode === 'keys') {
    const bindings = [
      ['全局搜索', 'Ctrl K'],
      ['查找文件', 'Ctrl P'],
      ['当前文件内查找', 'Ctrl F'],
      ['跳转到行', 'Ctrl G'],
      ['跳转到 Go 定义', 'F12 / Ctrl 单击'],
      ['查找同名引用', 'Shift F12'],
      ['Go 调用点', 'Alt F12 / 在函数声明上按 F12'],
      ['上一处 / 下一处改动', 'Shift F7 / F7'],
      ['折叠侧边栏', 'Ctrl B'],
      ['后退', backKeys],
      ['前进', nextKeys],
    ]
    for (const [a, b] of bindings) {
      const r = el('div', 'key', a)
      r.append(el('kbd', '', b))
      matches.append(r)
    }
    summary.textContent = 'macOS 可使用 ⌘ 代替 Ctrl'
    return
  }
  $('#resume').hidden = true
  if (mode === 'space') {
    const ac = (request = new AbortController())
    try {
      if (!spaces) {
        const data = await api<{ Spaces: Workspace[] }>(
          'workspace',
          { ws: '', worktree: '', repo: '' },
          ac.signal,
        )
        if (ac.signal.aborted) return
        spaces = data.Spaces
      }
      showRecent(spaces)
      for (const space of spaces) {
        const name = space.Name
        if (!name.toLowerCase().includes(q.toLowerCase())) continue
        row(
          name,
          space.Path === '.' ? '项目根目录' : space.Path,
          icon(name === ws ? 'check' : 'layers'),
          () => {
            if (name !== ws || picking()) openWorkspace(name)
          },
          name === ws
            ? '当前'
            : space.Layout === 'services'
              ? '基线与需求'
              : space.Layout === 'project'
                ? '项目'
                : '目录',
        )
      }
      if (!spaces.length) matches.append(note('还没有工作区。点击「新建工作区」，选择开发机上的项目目录。'))
    } catch (e) {
      if (!ac.signal.aborted) matches.append(note(String(e)))
      return
    }
  } else if (mode === 'worktree') {
    for (const name of ['', ...(worktrees || [])]) {
      const label = name || '基线 · services'
      if (!label.toLowerCase().includes(q.toLowerCase())) continue
      row(
        label,
        name ? 'worktrees/' + name : '',
        icon(name === worktree ? 'check' : 'branch'),
        () => {
          if (name !== worktree) openWorkspace(ws, name)
        },
        name === worktree ? '当前' : name ? '需求' : '基线',
      )
    }
  } else if (mode === 'repo') {
    for (const r of repos) {
      if (r.Name.toLowerCase().includes(q.toLowerCase()))
        row(
          r.Name,
          '',
          icon(r.Name === current.repo ? 'check' : 'repo'),
          () => load(selection('', false, 1, r.Name), 'push', true),
          r.Git ? 'Git' : '目录',
        )
    }
  } else {
    if (!q) {
      const recent = recents().filter(
        (r) => r.ws === ws && r.worktree === worktree && repos.some((repo) => repo.Name === r.repo),
      )
      const pages = [...recent, ...tabs.filter((t) => !recent.some((r) => same(t, r)))]
      matches.append(
        note('输入关键词查找' + titles[mode] + (pages.length ? '，或继续阅读最近打开的文件' : '')),
      )
      for (const t of pages)
        row(
          short(t.path) + (t.diff ? ' · Diff' : ''),
          (t.dep || t.repo) + '/' + t.path,
          t.diff ? icon('diff') : fileIcon(t.path),
          () => load(t),
          'L' + (t.at?.slice(1) || t.line),
        )
      choose(0)
      return
    }
    const id = sequence,
      ac = (request = new AbortController())
    const start = performance.now()
    const direct = mode === 'definition' && !modal.open
    if (direct) $('#definition').setAttribute('aria-busy', 'true')
    matches.append(note('正在检索…'))
    try {
      const res = await api<{ Items: Hit[]; Limited: boolean; Note?: string }>(
        'search',
        {
          mode,
          q,
          path: current.path,
          line: String(cursor.line),
          col: String(cursor.col),
          ...(mode === 'definition'
            ? {
                dep: current.dep || '',
                side: cursor.side,
                ...(current.base !== undefined ? { view: 'branch', base: current.base } : {}),
              }
            : {}),
          all: all ? '1' : '0',
          skipTests: mode === 'calls' && skipTests ? '1' : '0',
          generated: generated ? '1' : '0',
          regex: regex ? '1' : '0',
          exact: exact ? '1' : '0',
        },
        ac.signal,
      )
      if (ac.signal.aborted || id !== sequence) return
      matches.replaceChildren()
      summary.textContent = `${res.Items.length}${res.Limited ? '+（已截断）' : ''} 项  ·  ${Math.round(performance.now() - start)} ms   ${mode === 'ref' ? '· 文本匹配，包含声明' : mode === 'calls' ? '· Go 同名调用，可能包含不同类型的方法' : ''}`
      for (const h of res.Items) {
        const to = () => load({ ...selection(h.Path, false, h.Line || 1, h.Repo), dep: h.Dep })
        const here =
          !current.diff &&
          h.Repo === current.repo &&
          h.Path === current.path &&
          h.Dep === current.dep &&
          h.Line === cursor.line &&
          h.Column === cursor.col
        if (direct && res.Items.length === 1 && !res.Limited && !here) {
          to()
          return
        }
        if (h.Kind === 'call') {
          row(h.Text, h.Name + '  ·  ' + h.Repo + '/' + h.Path, icon('calls'), to, 'L' + h.Line)
          continue
        }
        const name = h.Name ? (h.Receiver ? h.Receiver + '.' : '') + h.Name : h.Text || short(h.Path)
        row(
          name,
          (h.Dep || h.Repo) + '/' + h.Path,
          h.Name ? icon('func') : fileIcon(h.Path),
          to,
          h.Line ? 'L' + h.Line : '',
        )
      }
      if (!res.Items.length)
        matches.append(
          note(
            mode === 'definition'
              ? res.Note || '未找到 Go 定义，可切换到全文搜索或检查依赖版本'
              : '没有匹配结果，试试切换检索范围',
          ),
        )
    } catch (e) {
      if (ac.signal.aborted) return
      matches.replaceChildren(note(String(e)))
    } finally {
      if (direct && ac === request) $('#definition').removeAttribute('aria-busy')
    }
    if (direct && !modal.open && !document.body.classList.contains('needs-login')) {
      modal.showModal()
      input.focus()
    }
  }
  if (!matches.childElementCount) matches.append(note('没有匹配项'))
  choose(0)
}
input.oninput = () => {
  cancel()
  matches.replaceChildren()
  delay = window.setTimeout(run, 140)
}
input.onkeydown = (e) => {
  if (e.key === 'ArrowDown' || e.key === 'ArrowUp') {
    e.preventDefault()
    choose(selected + (e.key === 'ArrowDown' ? 1 : -1))
  }
  if (e.key === 'Enter' && !e.isComposing) {
    e.preventDefault()
    matches.querySelectorAll('button')[selected]?.click()
  }
}
// A queued close event can fire after a new search has already opened.
modal.onclose = () => {
  if (!modal.open) cancel()
}
modal.onclick = (e) => {
  if (!picking() && e.target === modal) modal.close()
}
$('#dismiss').onclick = () => modal.close()
$('#space').onclick = () => popup('space')
$('#scope').onclick = () => popup('worktree')
$('#repo').onclick = () => popup('repo')
$('#keys').onclick = () => popup('keys')
$('#find').onclick = $('#search').onclick = () => popup('text')
$('#changes').onclick = () => setSide('changes')
$('#files').onclick = () => setSide('files')
function traverse(delta: -1 | 1) {
  if (loaded === current) remember(readingPage())
  history.go(delta)
}
$('#back').onclick = () => traverse(-1)
$('#next').onclick = () => traverse(1)
$('#definition').onclick = () => lookup('definition')
$('#refs').onclick = () => lookup('ref')
$('#calls').onclick = () => lookup('calls')
$('#split').onclick = () => setLayout('split')
$('#unified').onclick = () => setLayout('unified')
$('#earlier').onclick = () => stepChunk(-1)
$('#later').onclick = () => stepChunk(1)
$('#source').onclick = async () => {
  if (!diffDoc || current !== loaded) return
  const id = sequence
  const page = current
  let line = split?.sourceLine() ?? sourceLine(diffDoc.Source, page.line)
  if (page.base !== undefined) {
    try {
      const edits = await api<string>('diff', { path: page.path })
      if (id !== sequence) return
      if (/^\+\+\+ \/dev\/null$/m.test(edits)) {
        toast('本地文件已删除')
        return
      }
      line = workingLine(edits, line)
    } catch (e) {
      if (id === sequence) toast(String(e))
      return
    }
  }
  void load(selection(page.path, false, line))
}
$('#refresh').onclick = () => load(current, 'refresh')
$('#copy').onclick = async () => {
  try {
    await navigator.clipboard.writeText(url(current))
    toast('已复制当前行链接')
  } catch {
    remember()
    toast('已更新地址栏，请复制链接')
  }
}
function theme(dark: boolean) {
  document.body.classList.toggle('dark', dark)
  $('#theme').replaceChildren(icon(dark ? 'sun' : 'moon'))
  localStorage.setItem('readerTheme', dark ? 'dark' : 'light')
}
theme(localStorage.getItem('readerTheme') === 'dark')
$('#theme').onclick = () => theme(!document.body.classList.contains('dark'))
$('#collapse').onclick = () => document.body.classList.toggle('narrow')
$('#outlineToggle').onclick = () => document.body.classList.toggle(split ? 'showChunks' : 'flip')
const grip = $('#resize')
grip.onpointerdown = (e) => grip.setPointerCapture(e.pointerId)
grip.onpointermove = (e) => {
  if (grip.hasPointerCapture(e.pointerId))
    document.body.style.setProperty(
      '--side',
      Math.min(innerWidth * 0.5, Math.max(188, e.clientX - 48)) + 'px',
    )
}
document.addEventListener(
  'pointerdown',
  () => {
    if ($('#definition').hasAttribute('aria-busy')) cancel()
  },
  true,
)
function historyShortcut(e: KeyboardEvent) {
  if (e.isComposing || e.shiftKey) return
  if (
    e.target instanceof HTMLElement &&
    (e.target.isContentEditable || e.target.closest('input, textarea, select'))
  )
    return
  const command = mac && e.metaKey && !e.ctrlKey
  if (e.altKey || command) {
    if (e.key === 'ArrowLeft') return '#back'
    if (e.key === 'ArrowRight') return '#next'
  }
  if (command && !e.altKey) {
    if (e.key === '[' || e.code === 'BracketLeft') return '#back'
    if (e.key === ']' || e.code === 'BracketRight') return '#next'
  }
}
document.addEventListener(
  'keydown',
  (e) => {
    if (
      picking() ||
      document.body.classList.contains('needs-login') ||
      document.querySelector('#createWorkspace[open], #composer[open], #commentList[open]')
    )
      return
    if (e.key === 'Escape' && !modal.open) cancel()
    const mod = e.ctrlKey || e.metaKey,
      k = e.key.toLowerCase()
    if (mod && (k === 'k' || k === 'p')) {
      e.preventDefault()
      popup(k === 'k' ? 'text' : 'file')
    } else if (!modal.open) {
      const destination = historyShortcut(e)
      if (destination) {
        e.preventDefault()
        e.stopPropagation()
        const control = button(destination)
        if (control.disabled) toast(destination === '#back' ? '暂无可后退的代码位置' : '暂无可前进的代码位置')
        else control.click()
        return
      }
      if (e.key === 'F7' && diffDoc) {
        e.preventDefault()
        stepChunk(e.shiftKey ? -1 : 1)
      }
      if (e.key === 'F12') {
        e.preventDefault()
        lookup(e.altKey ? 'calls' : e.shiftKey ? 'ref' : 'definition')
      }
      if (mod && k === 'b') {
        e.preventDefault()
        button('#collapse').click()
      }
      if (mod && (k === 'f' || k === 'g') && !(e.target instanceof HTMLInputElement)) {
        e.preventDefault()
        e.stopPropagation()
        split?.expand()
        const view = split?.view ?? reader.view
        if (k === 'g') gotoLine(view)
        else openSearchPanel(view)
      }
    }
  },
  true,
)
function restore() {
  const p = new URLSearchParams(location.search)
  if (!ws) {
    pickWorkspace()
    return
  }
  const base = p.get('diff') === 'branch' ? p.get('base') || '' : undefined
  load(
    {
      ...selection(
        p.get('path') || '',
        base !== undefined || p.get('diff') === '1',
        Number(p.get('line')) || 1,
        p.get('repo') || '',
      ),
      base,
      at: p.get('at') || undefined,
      dep: !p.has('diff') ? p.get('dep') || undefined : undefined,
    },
    'restore',
    !p.has('path'),
  )
}
window.addEventListener('keydown', (e) => document.body.classList.toggle('mod', e.ctrlKey || e.metaKey))
window.addEventListener('keyup', (e) => document.body.classList.toggle('mod', e.ctrlKey || e.metaKey))
window.addEventListener('blur', () => document.body.classList.remove('mod'))
window.onpopstate = restore
restore()
