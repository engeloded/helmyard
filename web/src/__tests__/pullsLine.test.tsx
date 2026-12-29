import { describe, it, expect } from 'vitest'
import { screen } from '@testing-library/react'
import { PullsLine } from '../components/home/PullsLine'
import { renderInRouter } from './renderInRouter'

const counts = { failed: 2, ready: 1, running: 0, waiting: 5, review: 1, updated_at: '' }

describe('PullsLine', () => {
  it('counts what there is and leads to the page', async () => {
    renderInRouter(() => <PullsLine counts={counts} />)
    const link = await screen.findByRole('link')
    expect(link).toHaveTextContent('Pull requests: 2 failed · 1 ready · 1 to review')
    expect(link).toHaveAttribute('href', '/pulls')
  })

  it('is not there when there is nothing to say', async () => {
    renderInRouter(() => (
      <>
        <p>page</p>
        <PullsLine counts={{ ...counts, failed: 0, ready: 0, review: 0 }} />
        <PullsLine counts={undefined} />
      </>
    ))
    await screen.findByText('page')
    expect(screen.queryByRole('link')).toBeNull()
  })
})
