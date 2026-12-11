import { useEffect, useRef, type ClipboardEvent, type CSSProperties, type ReactNode } from 'react'
import { embedVideoHtml } from './sanitize'

// A minimal contentEditable rich-text editor for the reward description.
// It stores raw HTML in the existing description string field; sanitization
// happens render-side (RichTextView), so the admin reopens exactly what
// they typed. The parent remounts this editor per entity (the reward form
// is keyed by reward id), so the initial HTML is applied once on mount —
// re-applying on every update would clobber the caret mid-typing.

const TEXT_COLORS = [
  { label: 'Text color black', color: '#000000' },
  { label: 'Text color red', color: '#c0392b' },
  { label: 'Text color blue', color: '#2471a3' },
  { label: 'Text color green', color: '#1e8449' },
] as const

const BACKGROUND_COLORS = [
  { label: 'Background color yellow', color: '#f9e79f' },
  { label: 'Background color blue', color: '#aed6f1' },
  { label: 'Background color green', color: '#abebc9' },
] as const

const toolClass =
  'inline-flex h-8 min-w-8 items-center justify-center rounded-md px-1.5 text-sub text-ink transition-colors duration-140 hover:bg-subtle focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-tealdeep'

export function RichTextEditor({
  value,
  onChange,
  id,
  ariaLabel,
}: {
  value: string
  onChange: (html: string) => void
  id?: string
  ariaLabel?: string
}) {
  const editorRef = useRef<HTMLDivElement>(null)

  useEffect(() => {
    const el = editorRef.current
    if (el && el.innerHTML !== value) {
      el.innerHTML = value
    }
    // Mount-only: value is the initial HTML, later edits flow out via onInput.
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [])

  const runCommand = (command: string, arg?: string) => {
    const el = editorRef.current
    if (!el) {
      return
    }
    el.focus()
    try {
      document.execCommand(command, false, arg)
    } catch {
      // execCommand unavailable here (e.g. jsdom); the HTML is unchanged.
    }
    onChange(el.innerHTML)
  }

  const runBackgroundColor = (color: string) => {
    const el = editorRef.current
    if (!el) {
      return
    }
    el.focus()
    try {
      if (!document.execCommand('hiliteColor', false, color)) {
        document.execCommand('backColor', false, color)
      }
    } catch {
      // execCommand unavailable here (e.g. jsdom); the HTML is unchanged.
    }
    onChange(el.innerHTML)
  }

  const promptText = (message: string): string | null => {
    try {
      return window.prompt(message)
    } catch {
      return null
    }
  }

  const onPaste = (event: ClipboardEvent<HTMLDivElement>) => {
    event.preventDefault()
    const el = editorRef.current
    if (!el) {
      return
    }
    const text = event.clipboardData?.getData('text/plain') ?? ''
    if (!text) {
      return
    }
    let inserted = false
    try {
      inserted = document.execCommand('insertText', false, text)
    } catch {
      inserted = false
    }
    if (!inserted) {
      try {
        const selection = window.getSelection()
        if (selection && selection.rangeCount > 0) {
          const range = selection.getRangeAt(0)
          range.deleteContents()
          range.insertNode(document.createTextNode(text))
          range.collapse(false)
          selection.removeAllRanges()
          selection.addRange(range)
        } else {
          el.appendChild(document.createTextNode(text))
        }
      } catch {
        // No usable selection; the paste is dropped, never pasted as HTML.
      }
    }
    onChange(el.innerHTML)
  }

  return (
    <div className="rounded-md border border-line bg-surface transition-[border-color,box-shadow] duration-140 focus-within:border-tealdeep focus-within:ring-2 focus-within:ring-tealdeep">
      <div role="toolbar" aria-label="Text formatting" className="flex flex-wrap items-center gap-1 border-b border-line px-2 py-1.5">
        <ToolButton label="Bold" onClick={() => runCommand('bold')}>
          <strong aria-hidden="true">B</strong>
        </ToolButton>
        <ToolButton label="Italic" onClick={() => runCommand('italic')}>
          <em aria-hidden="true">I</em>
        </ToolButton>
        <ToolButton label="Underline" onClick={() => runCommand('underline')}>
          <u aria-hidden="true">U</u>
        </ToolButton>

        <span aria-hidden="true" className="mx-1 h-5 w-px bg-line" />

        <span role="group" aria-label="Text color" className="flex items-center gap-1">
          {TEXT_COLORS.map(({ label, color }) => (
            <ToolButton key={label} label={label} onClick={() => runCommand('foreColor', color)}>
              <span aria-hidden="true" style={{ color }}>
                A
              </span>
            </ToolButton>
          ))}
          <ToolButton label="Clear text color" onClick={() => runCommand('removeFormat')}>
            {'\u00d7'}
          </ToolButton>
        </span>

        <span role="group" aria-label="Background color" className="flex items-center gap-1">
          {BACKGROUND_COLORS.map(({ label, color }) => (
            <ToolButton key={label} label={label} onClick={() => runBackgroundColor(color)}>
              <span aria-hidden="true" className="block h-4 w-4 rounded-sm border border-line" style={{ backgroundColor: color }} />
            </ToolButton>
          ))}
          <ToolButton label="Clear background color" onClick={() => runBackgroundColor('transparent')}>
            {'\u00d7'}
          </ToolButton>
        </span>

        <span aria-hidden="true" className="mx-1 h-5 w-px bg-line" />

        <ToolButton
          label="Link"
          onClick={() => {
            const url = promptText('Link URL')
            if (url) {
              runCommand('createLink', url)
            }
          }}
        >
          Link
        </ToolButton>
        <ToolButton
          label="Image by URL"
          onClick={() => {
            const url = promptText('Image URL')
            if (url) {
              runCommand('insertImage', url)
            }
          }}
        >
          Image
        </ToolButton>
        <ToolButton
          label="Video by URL"
          onClick={() => {
            const url = promptText('Video URL')
            const html = url ? embedVideoHtml(url) : null
            if (html) {
              runCommand('insertHTML', html)
            }
          }}
        >
          Video
        </ToolButton>
      </div>

      <div
        ref={editorRef}
        id={id}
        role="textbox"
        aria-multiline="true"
        aria-label={ariaLabel}
        contentEditable
        suppressContentEditableWarning
        onInput={(event) => onChange(event.currentTarget.innerHTML)}
        onPaste={onPaste}
        className="min-h-24 w-full p-3 text-base text-ink outline-none"
      />
    </div>
  )
}

function ToolButton({
  label,
  onClick,
  children,
  style,
}: {
  label: string
  onClick: () => void
  children: ReactNode
  style?: CSSProperties
}) {
  return (
    <button
      type="button"
      aria-label={label}
      title={label}
      style={style}
      // Keep the editor's selection and focus: a toolbar press must not
      // blur the text being formatted (the click still fires).
      onMouseDown={(event) => event.preventDefault()}
      onClick={onClick}
      className={toolClass}
    >
      {children}
    </button>
  )
}