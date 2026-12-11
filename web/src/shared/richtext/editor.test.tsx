import { fireEvent, render, screen } from '@testing-library/react'
import { describe, expect, it, vi } from 'vitest'
import { RichTextEditor } from './RichTextEditor'

describe('RichTextEditor', () => {
  it('renders the formatting toolbar and the initial HTML', () => {
    render(<RichTextEditor value={'<p>Hi <strong>there</strong></p>'} onChange={() => {}} ariaLabel="Description" />)

    for (const name of ['Bold', 'Italic', 'Underline', 'Link', 'Image by URL', 'Video by URL']) {
      expect(screen.getByRole('button', { name })).toBeInTheDocument()
    }
    const textbox = screen.getByRole('textbox', { name: 'Description' })
    expect(textbox).toHaveAttribute('aria-multiline', 'true')
    expect(textbox.querySelector('strong')).toHaveTextContent('there')
  })

  it('reports edited HTML on input', () => {
    const onChange = vi.fn()
    render(<RichTextEditor value="<p>before</p>" onChange={onChange} ariaLabel="Description" />)
    const textbox = screen.getByRole('textbox', { name: 'Description' })

    textbox.innerHTML = '<p>after <em>edit</em></p>'
    fireEvent.input(textbox)

    expect(onChange).toHaveBeenCalledWith('<p>after <em>edit</em></p>')
  })

  it('does not crash when execCommand is unavailable (jsdom)', () => {
    const onChange = vi.fn()
    render(<RichTextEditor value="<p>keep me</p>" onChange={onChange} ariaLabel="Description" />)
    expect(() => {
      fireEvent.click(screen.getByRole('button', { name: 'Bold' }))
      fireEvent.click(screen.getByRole('button', { name: 'Text color red' }))
      fireEvent.click(screen.getByRole('button', { name: 'Background color blue' }))
    }).not.toThrow()
    // The unchanged HTML is synced back rather than lost.
    expect(onChange).toHaveBeenCalledWith('<p>keep me</p>')
  })

  it('does not crash on a video URL that is not an embeddable video', () => {
    vi.stubGlobal('prompt', vi.fn(() => 'https://evil.example/embed/1'))
    try {
      render(<RichTextEditor value="<p>keep me</p>" onChange={() => {}} ariaLabel="Description" />)
      expect(() => fireEvent.click(screen.getByRole('button', { name: 'Video by URL' }))).not.toThrow()
      expect(screen.getByRole('textbox', { name: 'Description' })).toHaveTextContent('keep me')
    } finally {
      vi.unstubAllGlobals()
    }
  })
})