interface Change {
  Path: string
  Status: string
  Added: number
  Removed: number
  Binary: boolean
}

export interface Review {
  Base: string
  Head: string
  MergeBase: string
  Warning: string
  Committed: Change[]
  Local: { Path: string; Text: string }[]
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
  mark: () => void
}

function label(cls: string, text: string) {
  const el = document.createElement('span')
  el.className = cls
  el.textContent = text
  return el
}

function totals(added: number, removed: number) {
  const node = label('totals', '')
  node.append(label('added', '+' + added), label('removed', '−' + removed))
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

function group(title: string, count: number) {
  const section = document.createElement('details')
  section.open = true
  const summary = document.createElement('summary')
  summary.append(title, label('count', String(count)))
  section.append(summary)
  return section
}

function fileRow(repo: string, path: string, status: string, open: () => void, base = '') {
  const row = document.createElement('button')
  row.type = 'button'
  row.className = 'change'
  row.dataset.repo = repo
  row.dataset.file = path
  row.dataset.base = base
  row.title = repo + '/' + path
  const parts = path.split('/')
  const text = label('change-name', '')
  text.append(label('label', parts.pop()!))
  if (parts.length) text.append(label('directory', parts.join('/')))
  row.append(label('change-status', status), text)
  row.onclick = open
  return row
}

function renderRepo(
  host: HTMLElement,
  repo: string,
  data: Review,
  opt: Options,
  update: (base: string) => void,
) {
  const rows = data.Committed
  host.replaceChildren(targetForm(data.Base, opt.bases.get(repo) || '', update))
  if (data.Warning) host.append(label('notice', data.Warning))
  else {
    const branch = group('分支已提交', rows.length)
    branch.title = data.MergeBase.slice(0, 8) + ' → ' + data.Head.slice(0, 8)
    let added = 0,
      removed = 0
    for (const item of rows) {
      const row = fileRow(repo, item.Path, item.Status, () => opt.open(repo, item.Path, data.Base), data.Base)
      if (!item.Binary) row.append(totals(item.Added, item.Removed))
      branch.append(row)
      added += item.Added
      removed += item.Removed
    }
    if (rows.length) branch.querySelector('summary')!.append(totals(added, removed))
    else branch.append(label('empty-note', '没有已提交的源码改动'))
    host.append(branch)
  }
  const local = group('本地未提交', data.Local.length)
  for (const item of data.Local)
    local.append(fileRow(repo, item.Path, item.Text, () => opt.open(repo, item.Path)))
  if (!data.Local.length) local.append(label('empty-note', '工作区干净'))
  host.append(local)
  opt.mark()
}

// Only scan other checkouts on request. A slow or unavailable repository
// must not prevent the current repository from rendering.
export async function drawChanges(tree: HTMLElement, opt: Options, signal: AbortSignal) {
  tree.replaceChildren()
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
      const block = group(repo, 0)
      const title = block.querySelector('summary')!
      title.replaceChildren(label('label', repo))
      title.title = repo
      block.className = 'review-repo'
      block.append(host)
      tree.append(block)
    } else tree.append(host)
    async function refresh() {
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
      } catch (e) {
        if (!signal.aborted) host.replaceChildren(label('notice', String(e)))
      }
    }
    return refresh
  })
  async function worker() {
    while (!signal.aborted && queue.length) await queue.shift()!()
  }
  await Promise.all([worker(), worker()])
}
