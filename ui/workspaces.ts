import { readerRequest } from './request'
import { createElement, Folder, ChevronRight } from 'lucide'

interface Listing {
  Root: string
  Dirs: string[]
}

// Browse on the server. Native file dialogs would select paths on the
// browser's machine instead of the development machine.
export function newWorkspace(openWorkspace: (name: string) => void) {
  const dialog = document.querySelector<HTMLDialogElement>('#createWorkspace')!
  const form = dialog.querySelector('form')!
  const name = dialog.querySelector<HTMLInputElement>('#spaceName')!
  const filter = dialog.querySelector<HTMLInputElement>('#folderFilter')!
  const path = dialog.querySelector<HTMLElement>('#dirPath')!
  const list = dialog.querySelector<HTMLElement>('#directories')!
  const up = dialog.querySelector<HTMLButtonElement>('#upDir')!
  const save = dialog.querySelector<HTMLButtonElement>('#saveSpace')!
  const hint = dialog.querySelector<HTMLElement>('#createHint')!
  const help = hint.textContent
  const headers = { 'X-Reader': '1' }
  let listing: Listing | undefined
  let current = '.'
  let pending: AbortController | undefined
  let saving = false
  let customName = false

  function message(error?: unknown) {
    hint.classList.toggle('error', !!error)
    hint.textContent = error instanceof Error ? error.message : help
  }
  function update() {
    up.disabled = saving || !!pending || current === '.'
    save.disabled = saving || !!pending || !listing || !name.value.trim()
    list.inert = saving || !!pending
    name.disabled = saving
    save.textContent = saving ? '正在创建…' : '创建并打开'
  }
  function render() {
    if (!listing) return
    const query = filter.value.trim().toLowerCase()
    list.replaceChildren()
    for (const dir of listing.Dirs) {
      if (!dir.toLowerCase().includes(query)) continue
      const btn = document.createElement('button')
      btn.type = 'button'
      btn.title = dir
      const text = document.createElement('span')
      text.className = 'label'
      text.textContent = dir
      const size = { width: '16', height: '16' }
      btn.append(createElement(Folder, size), text, createElement(ChevronRight, size))
      btn.onclick = () => browse(current === '.' ? dir : current + '/' + dir)
      list.append(btn)
    }
    if (!list.childElementCount) {
      const empty = document.createElement('p')
      empty.className = 'note'
      empty.textContent = query ? '没有匹配的子目录' : '没有更多子目录，可以直接选择当前目录。'
      list.append(empty)
    }
    list.scrollTop = 0
  }
  async function browse(rel: string) {
    pending?.abort()
    const ac = (pending = new AbortController())
    message()
    update()
    try {
      const response = await readerRequest('./api/directories?' + new URLSearchParams({ path: rel }), {
        headers,
        signal: ac.signal,
      })
      if (!response.ok) throw new Error((await response.text()).trim())
      const data: Listing = await response.json()
      if (ac.signal.aborted) return
      listing = data
      current = rel
      filter.value = ''
      const full = current === '.' ? data.Root : data.Root.replace(/\/$/, '') + '/' + current
      path.title = path.textContent = full
      path.scrollLeft = path.scrollWidth
      if (!customName) name.value = current === '.' ? '' : current.split('/').pop()!
      render()
    } catch (error) {
      if (!ac.signal.aborted) message(error)
    } finally {
      if (pending === ac) {
        pending = undefined
        update()
      }
    }
  }
  up.onclick = () => browse(current.split('/').slice(0, -1).join('/') || '.')
  filter.oninput = render
  filter.onkeydown = (e) => {
    if (e.key === 'Enter' && !e.isComposing) {
      e.preventDefault()
      if (!pending) list.querySelector('button')?.click()
    }
  }
  name.oninput = () => {
    customName = !!name.value.trim()
    message()
    update()
  }
  dialog.oncancel = (e) => {
    if (saving) e.preventDefault()
  }
  dialog.onclose = () => pending?.abort()
  for (const btn of dialog.querySelectorAll<HTMLButtonElement>('#cancelCreate,#goBack')) {
    btn.onclick = () => {
      if (!saving) dialog.close()
    }
  }
  form.onsubmit = async (e) => {
    e.preventDefault()
    if (save.disabled) return
    saving = true
    update()
    try {
      const response = await readerRequest('./api/workspace', {
        method: 'POST',
        headers: { ...headers, 'Content-Type': 'application/json' },
        body: JSON.stringify({ Name: name.value.trim(), Path: current }),
      })
      if (!response.ok) throw new Error((await response.text()).trim())
      const result: { Name: string } = await response.json()
      openWorkspace(result.Name)
    } catch (error) {
      saving = false
      message(error)
      update()
      name.focus()
    }
  }
  return () => {
    form.reset()
    list.replaceChildren()
    path.textContent = '正在读取目录…'
    current = '.'
    customName = false
    listing = undefined
    dialog.showModal()
    name.focus()
    void browse('.')
  }
}
