import { fireEvent, render, screen, waitFor } from '@testing-library/react'
import { MemoryRouter } from 'react-router-dom'
import { describe, expect, it, vi } from 'vitest'
import { BackLink, ExportLink, TextLink } from './link'
import { problem, stubFetch } from '../../test/fetch-stub'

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

// S17: ExportLink fetches instead of navigating, so a refused export is an
// inline message beside the link — never a page replaced by raw problem JSON.
describe('ExportLink fetch download (S17)', () => {
  it('shows the problem detail inline on refusal and keeps the anchor intact', async () => {
    const { calls } = stubFetch(() => problem(403, 'Exports are paused for this queue.'))
    render(<ExportLink href="/api/v1/redemptions.csv?status=awaiting">Export CSV</ExportLink>)

    const link = screen.getByRole('link', { name: 'Export CSV' })
    expect(link).toHaveAttribute('href', '/api/v1/redemptions.csv?status=awaiting')
    fireEvent.click(link)

    expect(await screen.findByRole('alert')).toHaveTextContent('Exports are paused for this queue.')
    expect(screen.getByRole('link', { name: 'Export CSV' })).toHaveAttribute(
      'href',
      '/api/v1/redemptions.csv?status=awaiting',
    )
    expect(document.querySelector('a[download]')).toBeNull()
    expect(calls).toContainEqual(
      expect.objectContaining({ path: '/redemptions.csv?status=awaiting', method: 'GET' }),
    )
  })

  function stubBlobDownload(response: Response) {
    const fetchFn = vi.fn(async () => response)
    vi.stubGlobal('fetch', fetchFn)
    URL.createObjectURL = vi.fn(() => 'blob:mock-export')
    URL.revokeObjectURL = vi.fn()
    let downloadedName: string | null = null
    let downloadedHref: string | null = null
    const clickSpy = vi
      .spyOn(HTMLAnchorElement.prototype, 'click')
      .mockImplementation(() => {
        const anchor = document.querySelector('a[download]')
        downloadedName = anchor?.getAttribute('download') ?? null
        downloadedHref = anchor?.getAttribute('href') ?? null
      })
    return {
      fetchFn,
      clickSpy,
      downloaded: () => ({ name: downloadedName, href: downloadedHref }),
    }
  }

  it('downloads the blob with the Content-Disposition filename on success', async () => {
    const { fetchFn, clickSpy, downloaded } = stubBlobDownload(
      new Response('name,points\nAda,10\n', {
        status: 200,
        headers: { 'Content-Disposition': 'attachment; filename="people.csv"' },
      }),
    )
    render(<ExportLink href="/api/v1/people.csv">Export CSV</ExportLink>)

    fireEvent.click(screen.getByRole('link', { name: 'Export CSV' }))

    await waitFor(() => expect(clickSpy).toHaveBeenCalled())
    expect(downloaded()).toEqual({ name: 'people.csv', href: 'blob:mock-export' })
    expect(URL.createObjectURL).toHaveBeenCalled()
    expect(screen.queryByRole('alert')).toBeNull()
    expect(fetchFn).toHaveBeenCalledWith('/api/v1/people.csv', { credentials: 'same-origin' })
    clickSpy.mockRestore()
  })

  it('falls back to the URL basename when there is no Content-Disposition', async () => {
    const { fetchFn, clickSpy, downloaded } = stubBlobDownload(
      new Response('name,points\nAda,10\n', { status: 200 }),
    )
    render(
      <ExportLink href="/api/v1/redemptions.csv?status=awaiting&reward_id=1">Export CSV</ExportLink>,
    )

    fireEvent.click(screen.getByRole('link', { name: 'Export CSV' }))

    await waitFor(() => expect(clickSpy).toHaveBeenCalled())
    expect(downloaded().name).toBe('redemptions.csv')
    expect(screen.queryByRole('alert')).toBeNull()
    expect(fetchFn).toHaveBeenCalledWith('/api/v1/redemptions.csv?status=awaiting&reward_id=1', {
      credentials: 'same-origin',
    })
    clickSpy.mockRestore()
  })

  it('falls back to a direct download anchor when blob URLs are unavailable', async () => {
    const { fetchFn, clickSpy, downloaded } = stubBlobDownload(
      new Response('name,points\nAda,10\n', { status: 200 }),
    )
    const urlStatics = URL as { createObjectURL?: unknown; revokeObjectURL?: unknown }
    const savedCreate = urlStatics.createObjectURL
    const savedRevoke = urlStatics.revokeObjectURL
    urlStatics.createObjectURL = undefined
    urlStatics.revokeObjectURL = undefined
    try {
      render(<ExportLink href="/api/v1/ledger.csv?month=2026-12">Export CSV</ExportLink>)
      fireEvent.click(screen.getByRole('link', { name: 'Export CSV' }))
      await waitFor(() => expect(clickSpy).toHaveBeenCalled())
      expect(downloaded()).toEqual({ name: 'ledger.csv', href: '/api/v1/ledger.csv?month=2026-12' })
      expect(screen.queryByRole('alert')).toBeNull()
      expect(fetchFn).toHaveBeenCalledWith('/api/v1/ledger.csv?month=2026-12', {
        credentials: 'same-origin',
      })
    } finally {
      urlStatics.createObjectURL = savedCreate
      urlStatics.revokeObjectURL = savedRevoke
      clickSpy.mockRestore()
    }
  })
})
