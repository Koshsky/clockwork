import type { Meta, StoryObj } from '@storybook/vue3-vite'
import { expect, fn, userEvent, waitFor, within } from 'storybook/test'
import TaskPlanning from './TaskPlanning.vue'
import { LABEL_WIDTH } from '../layout'
import type { DtoDetailedProcess, DtoResource } from '@/api'
import { t } from '@/i18n'

const now = new Date()
const y = now.getFullYear()
const day = (month: number, d: number) => new Date(y, month - 1, d)
const iso = (d: Date) =>
  `${d.getFullYear()}-${String(d.getMonth() + 1).padStart(2, '0')}-${String(d.getDate()).padStart(2, '0')}`

const resources: DtoResource[] = [
  { id: 1, code: 'И', title: 'Инженер', quantity: 7 },
  { id: 2, code: 'М', title: 'Монтажник', quantity: 4 },
  { id: 3, code: 'ПР', title: 'Производитель работ', quantity: 2 },
  { id: 4, code: 'РГ', title: 'Руководитель группы', quantity: 4 },
  { id: 5, code: 'РСИ', title: 'Руководитель службы инсталляции', quantity: 1 },
]

const taskTitles = [
  'Подписание Акта ввода в эксплуатацию',
  'Список затраченных материалов',
  'Тестирование комплекса систем телемедицины (MVS VEGA)',
  'Проведение инструктажа и передача инструкций мед персоналу',
  'Пуско-наладочные работы',
  'Инсталляция оконечного оборудования',
  'Предоставить карту сети',
  'Монтаж кабеленесущих систем',
  'Осмотр объекта',
]

const process = (startM: number, startD: number, endM: number, endD: number, id: number, offset: number): DtoDetailedProcess => ({
  id,
  title: 'Инсталляция',
  project_id: id,
  start_date: iso(day(startM, startD)),
  end_date: iso(day(endM, endD)),
  milestones: [
    { id: id * 100 + 1, title: 'Согласование сметы', content: 'Утверждение сметной документации заказчиком', date: iso(day(startM, startD + 4)) },
    { id: id * 100 + 2, title: 'Поставка материалов', content: 'Приёмка партии на склад', date: iso(day(startM, startD + 12)) },
    { id: id * 100 + 3, title: 'Окончание работ', content: 'Финал работ на объекте, подготовка к приёмке', date: iso(day(endM, Math.min(endD - 3, 28))) },
  ],
  tasks: taskTitles.map((title, i) => {
    const res = resources[(i % 5)]
    return {
      id: i + 1 + offset,
      title,
      process_id: id,
      start_date: iso(day(startM, startD + i * 2)),
      end_date: iso(day(startM, startD + i * 2 + 5)),
      resources: [{ id: res.id, assignment_id: i + 1 + offset, code: res.code, title: res.title, quantity: (i % 3) + 1 }],
    }
  }),
})

const meta: Meta<typeof TaskPlanning> = {
  title: 'Components/Planner/TaskPlanning',
  component: TaskPlanning,
  parameters: { layout: 'padded' },
  tags: ['autodocs'],
}

export default meta
type Story = StoryObj<typeof meta>

export const SingleProject: Story = {
  args: {
    processes: [process(7, 15, 8, 22, 1, 0)],
    resources,
    origin: '2026-07-01',
  },
}

export const MultipleProjects: Story = {
  args: {
    processes: [
      process(7, 15, 8, 22, 1, 0),
      process(8, 5, 9, 18, 2, 100),
    ],
    resources,
    origin: '2026-07-01',
  },
}

/** Decades — processes stretch across several decades */
export const YearDecades: Story = {
  args: {
    processes: [
      process(1, 5, 3, 20, 1, 0),
      process(2, 10, 5, 25, 2, 100),
    ],
    resources,
    origin: '2026-01-01',
    unit: 'decade',
  },
}

/**
 * The side panel is exactly one number wide: `LABEL_WIDTH` (planner/layout.ts)
 * drives every layer of it — the corner cell, the row and merged labels, the
 * resource codes and the group divider, which reads it through the
 * `--label-width` custom property. The guard is deliberate: these layers used to
 * repeat `180px` in their own styles, so changing the constant moved only some
 * of them and the panel split at the seams.
 */
export const LabelColumnLayers: Story = {
  tags: ['vitest'],
  args: {
    processes: [
      process(7, 15, 8, 22, 1, 0),
      process(8, 5, 9, 18, 2, 100),
    ],
    resources,
    origin: '2026-07-01',
  },
  play: async ({ canvasElement, step }) => {
    await new Promise((r) => setTimeout(r, 60))

    await step('every side-panel layer is LABEL_WIDTH wide', () => {
      const layers = Array.from(
        canvasElement.querySelectorAll<HTMLElement>('.th-corner, .rs-labels, .gg-merged, .gg-label'),
      )
      // corner + resource codes + at least one group label
      expect(layers.length).toBeGreaterThan(2)
      for (const layer of layers) {
        const width = Math.round(layer.getBoundingClientRect().width)
        expect(width, `${layer.className} is ${width}px wide`).toBe(LABEL_WIDTH)
      }
    })

    await step('the group divider starts where the side panel ends', () => {
      const groups = Array.from(canvasElement.querySelectorAll<HTMLElement>('.gg-group'))
      expect(groups.length).toBeGreaterThan(0)
      for (const group of groups) {
        expect(getComputedStyle(group, '::after').left).toBe(`${LABEL_WIDTH}px`)
      }
    })

    await step('the corner and the label column share one right edge', () => {
      const corner = canvasElement.querySelector<HTMLElement>('.th-corner')
      const label = canvasElement.querySelector<HTMLElement>('.gg-merged, .gg-label')
      expect(corner).toBeTruthy()
      expect(label).toBeTruthy()
      expect(Math.round(corner!.getBoundingClientRect().right)).toBe(
        Math.round(label!.getBoundingClientRect().right),
      )
    })
  },
}

const openContributor = fn()

export const WeeklyResourceBreakdown: Story = {
  tags: ['vitest'],
  args: {
    origin: '2026-11-09',
    unit: 'week',
    resources: [
      { id: 8, code: 'ENG', title: 'Engineers' },
      { id: 9, code: 'INS', title: 'Installers' },
    ],
    processes: [
      {
        id: 1, title: 'Installation', project_code: 'КО_505', start_date: '2026-11-09', end_date: '2026-11-15',
        tasks: [
          { id: 73, title: 'Install', start_date: '2026-11-09', end_date: '2026-11-09', resources: [{ id: 8, quantity: 2 }] },
          { id: 74, title: 'Inspect', start_date: '2026-11-09', end_date: '2026-11-09', resources: [{ id: 8, quantity: 1 }] },
          { id: 75, title: 'Assemble', start_date: '2026-11-10', end_date: '2026-11-10', resources: [{ id: 9, quantity: 3 }] },
        ],
      },
    ],
    calendar: [
      { resource_id: 8, periods: [
        { start_date: '2026-11-09', end_date: '2026-11-09', available: 4 },
        { start_date: '2026-11-10', end_date: '2026-11-15', available: 1 },
      ] },
      { resource_id: 9, periods: [{ start_date: '2026-11-09', end_date: '2026-11-15', available: 1 }] },
    ],
    onEdit: openContributor,
  },
  play: async ({ canvasElement, step }) => {
    openContributor.mockClear()
    const body = within(canvasElement.ownerDocument.body)
    const resourceCell = (id: number) => waitFor(() => {
      const button = canvasElement.querySelector<HTMLButtonElement>(`[data-resource-id="${id}"][data-date="2026-11-09"]`)
      if (!button) throw new Error(`Resource cell ${id} is missing`)
      return button
    })
    const panel = async (resource: string) => {
      const dialog = await body.findByRole('dialog', { name: t('ui.resource.breakdown', { resource }) })
      await waitFor(() => expect(dialog).toBeVisible())
      return dialog
    }
    const expandProject = async (container: HTMLElement) => {
      const groups = container.querySelectorAll('details')
      expect(groups).toHaveLength(1)
      expect(groups[0]).not.toHaveAttribute('open')
      const summary = groups[0].querySelector('summary')!
      expect(summary).toHaveTextContent('КО_505')
      await userEvent.click(summary)
      expect(groups[0]).toHaveAttribute('open')
    }
    const engineers = await resourceCell(8)
    const installers = await resourceCell(9)

    await step('show daily demand in a full-height drawer', async () => {
      expect(engineers).toHaveTextContent('3/1')
      await userEvent.click(engineers)
      const details = await panel('Engineers')
      expect(details).toHaveAttribute('aria-modal', 'true')
      const viewport = canvasElement.ownerDocument.documentElement
      await waitFor(() => {
        const bounds = details.getBoundingClientRect()
        expect(Math.round(bounds.top)).toBe(0)
        expect(Math.round(bounds.right)).toBe(viewport.clientWidth)
        expect(Math.round(bounds.bottom)).toBe(viewport.clientHeight)
        expect(Math.round(bounds.width)).toBe(Math.round(Math.min(440, viewport.clientWidth * 0.96)))
      })
      const days = details.querySelectorAll('section')
      expect(days).toHaveLength(7)
      expect(days[0].querySelector('time')).toHaveAttribute('datetime', '2026-11-09')
      expect(days[0]).toHaveTextContent(t('ui.resource.daily', { used: 3, available: 4 }))
      const close = within(details).getByRole('button', { name: t('common.close') })
      expect(close).toHaveFocus()
      close.dispatchEvent(new KeyboardEvent('keydown', { key: 'Tab', shiftKey: true, bubbles: true, cancelable: true }))
      expect(days[0].querySelector('summary')).toHaveFocus()
      await expandProject(days[0])
      const task = within(days[0]).getByRole('button', { name: /^Install$/ })
      expect(task).toBeVisible()
      expect(task.closest('li')).toHaveTextContent('2')
      expect(within(days[0]).getByRole('button', { name: /^Inspect$/ })).toBeVisible()
      expect(days[1].querySelector('time')).toHaveAttribute('datetime', '2026-11-10')
      expect(days[1]).toHaveTextContent(t('ui.resource.daily', { used: 0, available: 1 }))
      expect(within(days[1]).queryByRole('button')).not.toBeInTheDocument()
      expect(engineers).toHaveAttribute('aria-pressed', 'true')
      expect(installers).toBeVisible()
    })

    await step('close the drawer and inspect another resource', async () => {
      await userEvent.keyboard('{Escape}')
      await waitFor(() => expect(body.queryByRole('dialog')).not.toBeInTheDocument())
      expect(engineers).toHaveAttribute('aria-pressed', 'false')
      expect(engineers).toHaveFocus()

      await userEvent.click(installers)
      const dialog = await panel('Installers')
      await expandProject(dialog)
      const details = within(dialog)
      expect(details.getByRole('button', { name: 'Assemble' })).toBeVisible()
      expect(details.getByText(t('ui.resource.deficit', { count: 2 }))).toBeVisible()
      expect(engineers).toHaveAttribute('aria-pressed', 'false')
      expect(installers).toHaveAttribute('aria-pressed', 'true')
      await userEvent.click(details.getByRole('button', { name: t('common.close') }))
      await waitFor(() => expect(body.queryByRole('dialog')).not.toBeInTheDocument())
      expect(installers).toHaveAttribute('aria-pressed', 'false')
    })

    await step('open a contributing task from the panel', async () => {
      await userEvent.click(engineers)
      const dialog = await panel('Engineers')
      await expandProject(dialog)
      const details = within(dialog)
      await userEvent.click(details.getByRole('button', { name: /^Install$/ }))
      expect(openContributor).toHaveBeenCalledWith(73)
      await waitFor(() => expect(body.queryByRole('dialog')).not.toBeInTheDocument())
    })
  },
}
