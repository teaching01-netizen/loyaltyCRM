import { render, screen } from '@testing-library/react'
import { describe, expect, it } from 'vitest'
import { BottomDialog } from './dialog'

describe('BottomDialog floating surface', () => {
  it('renders the shared sheet recipe: rounded-t-3xl + shadow-sheet', () => {
    render(
      <BottomDialog open title="End class" onOpenChange={() => {}}>
        <p>Sheet body</p>
      </BottomDialog>,
    )
    const dialog = screen.getByRole('dialog')
    expect(dialog).toHaveTextContent('End class')
    expect(dialog.className).toContain('rounded-t-3xl')
    expect(dialog.className).toContain('shadow-sheet')
    expect(dialog.className).not.toContain('rounded-t-xl')
    expect(dialog.className).not.toContain('shadow-float')
  })
})