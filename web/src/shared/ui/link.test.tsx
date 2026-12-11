import { render, screen } from '@testing-library/react'
import { MemoryRouter } from 'react-router-dom'
import { describe, expect, it } from 'vitest'
import { BackLink, ExportLink, TextLink } from './link'

describe('staff links', () => {
  it('TextLink renders a router link with the underlined Tier N style', () => {
    render(
      <MemoryRouter>
        <TextLink to="/admin/students">Ledger</TextLink>
      </MemoryRouter>,
    )
    const link = screen.getByRole('link', { name: 'Ledger' })
    expect(link).toHaveAttribute('href', '/admin/students')
    expect(link.className).toContain('underline')
    expect(link.className).toContain('text-tealdeep')
  })

  it('BackLink carries a chevron and the destination name', () => {
    render(
      <MemoryRouter>
        <BackLink to="/rooms/3">Back to the class</BackLink>
      </MemoryRouter>,
    )
    const link = screen.getByRole('link', { name: 'Back to the class' })
    expect(link.querySelector('svg')).not.toBeNull()
  })

  it('ExportLink is a bordered button with a download icon', () => {
    render(<ExportLink href="/api/v1/x.csv">Export CSV</ExportLink>)
    const link = screen.getByRole('link', { name: 'Export CSV' })
    expect(link.className).toContain('border-line')
    expect(link.querySelector('svg')).not.toBeNull()
  })
})
