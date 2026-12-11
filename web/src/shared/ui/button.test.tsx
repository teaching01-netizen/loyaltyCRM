import { fireEvent, render, screen } from '@testing-library/react'
import { describe, expect, it, vi } from 'vitest'
import { Button, buttonClass } from './button'

describe('Button pending', () => {
  it('shows a spinner, the pending label and aria-busy while pending', () => {
    render(
      <Button pending pendingLabel="Saving">
        Save campaign
      </Button>,
    )
    const button = screen.getByRole('button')
    expect(button).toBeDisabled()
    expect(button).toHaveAttribute('aria-busy', 'true')
    expect(screen.getByTestId('button-spinner')).toBeInTheDocument()
    expect(screen.getByText('Saving')).toBeInTheDocument()
    // Both labels stay mounted in the shared grid cell, so the button
    // width (and the Cancel beside it) never jumps on pending.
    expect(screen.getByText('Save campaign')).toBeInTheDocument()
  })

  it('is a plain enabled button when not pending', () => {
    const onClick = vi.fn()
    render(<Button onClick={onClick}>Save</Button>)
    const button = screen.getByRole('button', { name: 'Save' })
    expect(button).not.toBeDisabled()
    expect(button).not.toHaveAttribute('aria-busy')
    expect(screen.queryByTestId('button-spinner')).not.toBeInTheDocument()
    fireEvent.click(button)
    expect(onClick).toHaveBeenCalledTimes(1)
  })

  it('pending without a pendingLabel keeps the label and shows the spinner', () => {
    render(<Button pending>Working</Button>)
    expect(screen.getByRole('button', { name: 'Working' })).toBeDisabled()
    expect(screen.getByTestId('button-spinner')).toBeInTheDocument()
  })

  it('dangerQuiet is a bordered Tier C control, not a bare red word', () => {
    render(
      <Button variant="dangerQuiet" size="xs">
        End class
      </Button>,
    )
    const button = screen.getByRole('button', { name: 'End class' })
    expect(button.className).toContain('border-red/50')
    expect(button.className).toContain('md:h-8')
  })

  it('buttonClass styles a link as a secondary xs button', () => {
    expect(buttonClass({ variant: 'secondary', size: 'xs' })).toContain('border-line')
    expect(buttonClass({ variant: 'secondary', size: 'xs' })).toContain('md:h-8')
  })

  it('every button variant carries the shared focus ring and press scale', () => {
    for (const variant of ['primary', 'danger', 'dangerQuiet', 'secondary', 'quiet'] as const) {
      const cls = buttonClass({ variant })
      expect(cls).toContain('focus-visible:outline-2')
      expect(cls).toContain('focus-visible:outline-offset-2')
      expect(cls).toContain('focus-visible:outline-tealdeep')
      expect(cls).toContain('active:scale-[0.98]')
    }
  })

  it('a rendered Button exposes the focus ring class', () => {
    render(<Button>Save</Button>)
    expect(screen.getByRole('button', { name: 'Save' }).className).toContain(
      'focus-visible:outline-tealdeep',
    )
  })
})
