import { fireEvent, screen } from '@testing-library/react'
import { describe, expect, it } from 'vitest'
import { stubFetch, problem } from '../test/fetch-stub'
import { mountPocket } from '../test/mount-pocket'
import { StudentRewardsRoute } from './student-rewards'

const CATALOGUE = {
  balance: 240,
  rewards: [
    {
      reward_id: 1,
      name: 'Coffee voucher',
      description: '<p>Free <strong>coffee</strong> today</p><script>alert(1)</script>',
      image_url: '',
      points: 150,
      ends_on: '2027-01-01',
      redeemed: false,
      insufficient_point: false,
    },
    {
      reward_id: 2,
      name: 'Movie ticket',
      description: '',
      image_url: '',
      points: 300,
      ends_on: '2027-01-01',
      redeemed: false,
      insufficient_point: true,
    },
  ],
}

function stubCatalogue() {
  stubFetch((path, method) => {
    if (method === 'GET' && path === '/student/rewards') return { status: 200, body: CATALOGUE }
    if (method === 'GET' && path === '/student/bag')
      return {
        status: 200,
        body: {
          student: { student_id: 's1', wcode: 'W000001', full_name: 'Test', balance: 240 },
          months: [],
          month: '',
          entries: [],
          bag: [],
        },
      }
    if (method === 'GET' && path === '/student/me')
      return {
        status: 200,
        body: {
          student: { student_id: 's1', wcode: 'W000001', full_name: 'Test', balance: 240 },
          classes: [],
        },
      }
    return problem(404, 'not stubbed')
  })
}

function renderStudentRewards() {
  return mountPocket({
    kind: { type: 'login' },
    route: '/student/rewards',
    children: <StudentRewardsRoute />,
  })
}

describe('StudentRewards rich descriptions', () => {
  it('renders the description sanitized in the detail sheet: formatting visible, script absent', async () => {
    stubCatalogue()
    const { container } = renderStudentRewards()

    expect(await screen.findByRole('heading', { name: 'Rewards' })).toBeInTheDocument()
    fireEvent.click(await screen.findByText('Coffee voucher'))

    const strong = await screen.findByText('coffee')
    expect(strong.tagName).toBe('STRONG')
    expect(container.querySelector('script')).toBeNull()
    expect(container.innerHTML).not.toContain('<script')
    expect(container.textContent).not.toContain('alert(1)')
  })
})