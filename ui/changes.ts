import { createElement, FolderClosed, Book } from 'lucide'

interface Stats {
  Added: number
  Removed: number
  Binary: boolean
}

interface Change extends Stats {
  Path: string
  Status: string
}

export interface Review {
  Base: string
  Head: string
  MergeBase: string
  Warning: string
  Committed: Change[]
  Local: { Path: string; Text: string; Stats?: Stats }[]
}

interface Options {
  repo: string
  others: string[]
  all: boolean
  bases: Map<string, string>
  fetch: (repo: string, base: string, signal: AbortSignal) => Promise<Review>
  selectAll: (all: boolean) => void
  open: (repo: string, path: string, base?: string) => void
  targetChanged: (repo: string, base: string) => void
  mark: (repo: string, reveal: boolean) => void
}

function label(cls: string, text: string) {
  const el = document.createElement('span')
  el.className = cls
  el.textContent = text
  return el
}

function totals(added: number, removed: number) {
  const node = label('totals', '')
  if (added) node.append(label('added', '+' + added))
  if (removed) node.append(label('removed', '−' + removed))
  return node
}

function targetForm(base: string, requested: string, update: (value: string) => void) {
  const detail = document.createElement('details')
  detail.className = 'target'
  const title = document.createElement('summary')
  title.title = '修改比较目标，留空恢复默认分支'
  title.append('对比 ', label('label', base || '选择目标分支'), label('edit', '更改'))
  const form = document.createElement('form')
  const input = document.createElement('input')
  input.placeholder = '留空使用默认分支'
  input.setAttribute('aria-label', '目标分支')
  input.value = requested
  input.maxLength = 256
  const apply = document.createElement('button')
  apply.textContent = '应用'
  form.append(input, apply)
  form.onsubmit = (e) => {
    e.preventDefault()
    update(input.value.trim())
  }
  detail.append(title, form)
  return detail
}

interface FileChange {
  path: string
  status: string
  stats?: Stats
}

interface Folder {
  path: string
  folders: Map<string, Folder>
  files: FileChange[]
  count: number
  added: number
  removed: number
  missing: number
}

function folder(path: string): Folder {
  return { path, folders: new Map(), files: [], count: 0, added: 0, removed: 0, missing: 0 }
}

// Build from Git paths, not the filesystem. This includes deleted directories
// and avoids a round trip per expanded node.
function changeTree(files: FileChange[]) {
  const root = folder('')
  for (const file of files) {
    const parts = file.path.split('/')
    parts.pop()
    let node = root
    function include(node: Folder) {
      node.count++
      if (!file.stats || file.stats.Binary) node.missing++
      else {
        node.added += file.stats.Added
        node.removed += file.stats.Removed
      }
    }
    include(node)
    for (const part of parts) {
      let child = node.folders.get(part)
      if (!child) {
        child = folder(node.path ? node.path + '/' + part : part)
        node.folders.set(part, child)
      }
      node = child
      include(node)
    }
    node.files.push(file)
  }
  return root
}

// A page visit is scoped to one workspace and worktree. Distinguish matching
// directory names in different repositories, comparison bases and local edits.
const expanded = new Map<string, boolean>()
function group(
  key: string[],
  cls: 'review-repo' | 'change-group' | 'change-dir',
  title: string,
  node?: Folder,
) {
  const section = document.createElement('details')
  section.className = cls
  const id = JSON.stringify(key)
  section.dataset.changeNode = id
  section.open = expanded.get(id) ?? cls !== 'change-dir'
  section.ontoggle = () => {
    if (section.isConnected) expanded.set(id, section.open)
  }
  const summary = document.createElement('summary')
  const glyph = cls === 'review-repo' ? Book : cls === 'change-dir' ? FolderClosed : null
  if (glyph) summary.append(createElement(glyph, { width: '15', height: '15' }))
  summary.title = node?.path || title
  const info = label('change-info', '')
  const name = label('change-title', '')
  const text = label('label', '')
  for (const part of title.split(/(?<=\/)/)) {
    if (text.hasChildNodes()) text.append(document.createElement('wbr'))
    text.append(part)
  }
  name.append(text)
  info.append(name)
  if (node) {
    name.append(label('count', String(node.count)))
    if (node.added || node.removed) info.append(totals(node.added, node.removed))
    if (node.missing) {
      name.append(label('partial', '∗'))
      summary.title += ` · ${node.missing} 个文件无可用行数统计`
    }
  }
  summary.append(info)
  section.append(summary)
  return section
}

function renderGroup(repo: string, base: string | undefined, files: FileChange[], opt: Options) {
  const local = base === undefined
  const root = changeTree(files)
  const key = [repo, base ?? '']
  const section = group(key, 'change-group', local ? '本地未提交' : '分支已提交', root)
  section.dataset.view = local ? 'local' : 'branch'
  if (!root.count) section.append(label('empty-note', local ? '工作区干净' : '没有已提交的源码改动'))
  function render(host: HTMLElement, node: Folder, depth: number) {
    for (let child of [...node.folders.values()].sort((a, b) => a.path.localeCompare(b.path))) {
      // Compact only chains with no intervening files or sibling directories.
      while (!child.files.length && child.folders.size === 1) child = child.folders.values().next().value!
      const title = child.path.slice(node.path ? node.path.length + 1 : 0)
      const block = group([...key, child.path], 'change-dir', title, child)
      block.dataset.dir = child.path
      block.style.setProperty('--depth', String(depth))
      render(block, child, depth + 1)
      host.append(block)
    }
    for (const item of node.files.sort((a, b) => a.path.localeCompare(b.path))) {
      const row = document.createElement('button')
      row.type = 'button'
      row.className = 'change'
      row.style.setProperty('--depth', String(depth))
      row.dataset.repo = repo
      row.dataset.file = item.path
      row.dataset.base = base ?? ''
      row.dataset.status = item.status
      row.title = repo + '/' + item.path
      const info = label('change-info', '')
      info.append(label('change-name label', item.path.slice(item.path.lastIndexOf('/') + 1)))
      row.append(label('change-status', item.status), info)
      const stats = item.stats
      if (stats && !stats.Binary && (stats.Added || stats.Removed))
        info.append(totals(stats.Added, stats.Removed))
      else if (!stats || stats.Binary) row.title += stats?.Binary ? ' · 二进制文件' : ' · 行数统计不可用'
      row.onclick = () => opt.open(repo, item.path, base)
      host.append(row)
    }
  }
  render(section, root, 0)
  return section
}

function renderRepo(
  host: HTMLElement,
  repo: string,
  data: Review,
  opt: Options,
  update: (base: string) => void,
) {
  host.replaceChildren(targetForm(data.Base, opt.bases.get(repo) || '', update))
  if (data.Warning) host.append(label('notice', data.Warning))
  else {
    const branch = renderGroup(
      repo,
      data.Base,
      data.Committed.map((item) => ({ path: item.Path, status: item.Status, stats: item })),
      opt,
    )
    branch.title = data.MergeBase.slice(0, 8) + ' → ' + data.Head.slice(0, 8)
    host.append(branch)
  }
  host.append(
    renderGroup(
      repo,
      undefined,
      data.Local.map((item) => ({ path: item.Path, status: item.Text, stats: item.Stats })),
      opt,
    ),
  )
}

function setExpanded(host: HTMLElement, open: boolean) {
  for (const block of host.querySelectorAll<HTMLDetailsElement>('details[data-change-node]')) {
    expanded.set(block.dataset.changeNode!, open)
    block.open = open
  }
}

// Only scan other checkouts on request. A slow or unavailable repository
// must not prevent the current repository from rendering.
export async function drawChanges(tree: HTMLElement, opt: Options, signal: AbortSignal) {
  tree.replaceChildren()
  let bulk: boolean | undefined
  for (const open of [true, false]) {
    document.querySelector(open ? '#expandChanges' : '#collapseChanges')!.addEventListener(
      'click',
      () => {
        bulk = open
        setExpanded(tree, open)
      },
      { signal },
    )
  }
  if (opt.others.length) {
    const toggle = document.createElement('div')
    toggle.className = 'review-scope'
    for (const all of [false, true]) {
      const btn = document.createElement('button')
      btn.textContent = all ? '全部仓库 · ' + (1 + opt.others.length) : '当前仓库'
      btn.setAttribute('aria-pressed', String(all === opt.all))
      btn.onclick = () => opt.selectAll(all)
      toggle.append(btn)
    }
    tree.append(toggle)
  }
  const names = opt.all ? [opt.repo, ...opt.others] : [opt.repo]
  const queue = names.map((repo) => {
    const host = document.createElement('div')
    host.className = 'review'
    if (opt.all) {
      const block = group([repo], 'review-repo', repo)
      block.append(host)
      tree.append(block)
    } else tree.append(host)
    async function refresh(initial = false) {
      host.replaceChildren(label('empty-note', '正在读取改动…'))
      try {
        const data = await opt.fetch(repo, opt.bases.get(repo) || '', signal)
        if (signal.aborted) return
        renderRepo(host, repo, data, opt, (base) => {
          if (base) opt.bases.set(repo, base)
          else opt.bases.delete(repo)
          opt.targetChanged(repo, base)
          void refresh()
        })
        if (initial && bulk !== undefined) setExpanded(host, bulk)
        opt.mark(repo, !initial || bulk !== false)
      } catch (e) {
        if (!signal.aborted) host.replaceChildren(label('notice', String(e)))
      }
    }
    return () => refresh(true)
  })
  async function worker() {
    while (!signal.aborted && queue.length) await queue.shift()!()
  }
  await Promise.all([worker(), worker()])
}
