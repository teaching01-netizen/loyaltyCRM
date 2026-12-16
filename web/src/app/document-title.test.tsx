import { act, render, waitFor } from '@testing-library/react'
import { createMemoryRouter, Outlet, RouterProvider, type RouteObject } from 'react-router-dom'
import { describe, expect, it } from 'vitest'
import { DocumentTitle } from './document-title'
import { router } from './router'

function Page({ label }: { label: string }) {
  return <h1>{label}</h1>
}

describe('DocumentTitle', () => {
  it('follows the deepest titled match and falls back to the app name', async () => {
    document.title = 'stale title'
    const memoryRouter = createMemoryRouter(
      [
        {
          element: (
            <>
              <DocumentTitle />
              <Outlet />
            </>
          ),
          children: [
            { path: '/courses', element: <Page label="Courses" />, handle: { title: 'Class attendance' } },
            { path: '/rooms/:id', element: <Page label="Room" />, handle: { title: 'Class room' } },
            { path: '/untitled', element: <Page label="Untitled" /> },
          ],
        },
      ],
      { initialEntries: ['/courses'] },
    )
    render(<RouterProvider router={memoryRouter} />)
    await waitFor(() => expect(document.title).toBe('Class attendance · Check-in'))

    await act(async () => {
      await memoryRouter.navigate('/rooms/7')
    })
    await waitFor(() => expect(document.title).toBe('Class room · Check-in'))

    await act(async () => {
      await memoryRouter.navigate('/untitled')
    })
    await waitFor(() => expect(document.title).toBe('Check-in'))
  })

  it('gives every page in the app router table a document title', () => {
    const missing: string[] = []
    const walk = (routes: RouteObject[], parent: string) => {
      for (const route of routes) {
        const path = 'path' in route && route.path ? (route.path.startsWith('/') ? route.path : `${parent}/${route.path}`) : parent
        const children = 'children' in route ? route.children : undefined
        if (children?.length) {
          walk(children, path)
          continue
        }
        const title = ('handle' in route ? (route.handle as { title?: unknown } | undefined)?.title : undefined)
        if (typeof title !== 'string' || !title.trim()) {
          missing.push(path || '(layout)')
        }
      }
    }
    walk(router.routes, '')
    expect(missing).toEqual([])
  })
})
