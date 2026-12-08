import { render } from '@testing-library/react'
import { Bar, BarChart } from 'recharts'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import { I18nProvider } from '../../i18n/I18nProvider'
import WeeklyChart from './WeeklyChart'

// recharts draws nothing without a size; jsdom has no layout.
beforeEach(() => {
  vi.stubGlobal(
    'ResizeObserver',
    class {
      observe() {}
      unobserve() {}
      disconnect() {}
    }
  )
  vi.spyOn(HTMLElement.prototype, 'getBoundingClientRect').mockReturnValue(new DOMRect(0, 0, 600, 300))
})

describe('WeeklyChart', () => {
  // Types and build stay green when recharts no longer recognises React's elements,
  // and the dashboard then shows an empty box.
  it('draws one bar segment per non-zero value', async () => {
    const { container } = render(
      <I18nProvider>
        <WeeklyChart
          data={[
            { label: 'Mon', present: 5, late: 1, absent: 1 },
            { label: 'Tue', present: 4, late: 0, absent: 2 },
          ]}
        />
      </I18nProvider>
    )
    await vi.waitFor(() => expect(container.querySelectorAll('path.recharts-rectangle')).toHaveLength(5))
  })
})

// recharts flattens fragments with react-is; one older than React misses them and
// silently drops the series inside (package.json `overrides`).
describe('recharts with this React', () => {
  it('draws a series wrapped in a fragment', async () => {
    const { container } = render(
      <BarChart width={300} height={200} data={[{ n: 1 }]}>
        <>
          <Bar dataKey="n" isAnimationActive={false} />
        </>
      </BarChart>
    )
    await vi.waitFor(() => expect(container.querySelectorAll('path.recharts-rectangle')).toHaveLength(1))
  })
})
