import type { Meta, StoryObj } from '@storybook/vue3-vite'
import SidePanel from './SidePanel.vue'
import { argTypes } from './argTypes'

const meta = {
  title: 'Components/Common/SidePanel',
  component: SidePanel,
  argTypes,
  parameters: { layout: 'fullscreen' },
} satisfies Meta<typeof SidePanel>

export default meta

export const Open: StoryObj<typeof meta> = {
  args: { open: true, title: 'Details' },
  render: (args) => ({
    components: { SidePanel },
    setup: () => ({ args }),
    template: '<SidePanel v-bind="args"><p>Details for the selected item.</p></SidePanel>',
  }),
}
