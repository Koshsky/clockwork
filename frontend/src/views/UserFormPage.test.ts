// @vitest-environment jsdom
import { afterEach, beforeEach, expect, it, vi } from 'vitest'
import { createApp, nextTick } from 'vue'
import { createPinia } from 'pinia'
import UserFormPage from './UserFormPage.vue'

const fake = vi.hoisted(() => ({
  updateUser: vi.fn(), updateManager: vi.fn(), loadAdminUser: vi.fn(), loadUsers: vi.fn(),
  candidateUsers: [{ id: 501, name: 'Zulu', preset: 'manager' }, { id: 2, name: 'Alpha', preset: 'manager' }],
}))
vi.mock('../store', async () => {
  const { defineStore } = await import('pinia')
  const { ref } = await import('vue')
  return {
    useAppStore: defineStore('form-test-app', () => ({
      adminUsers: ref([]), users: ref(fake.candidateUsers), adminUsersError: ref(null),
      updateUser: fake.updateUser, updateManager: fake.updateManager, loadAdminUser: fake.loadAdminUser, loadUsers: fake.loadUsers,
    })),
    useAuthStore: () => ({ user: { preset: 'admin' } }),
    useRbacStore: () => ({ permsLoaded: true, myPermissions: [], presets: [], can: () => true, ensurePresets: () => {} }),
  }
})
vi.mock('@/store/data/uiServices', () => ({ applicationData: {} }))
vi.mock('vue-router', () => ({ useRoute: () => ({ name: 'user-edit', params: { id: '7' } }), useRouter: () => ({ push: vi.fn() }) }))
vi.mock('../components/common', () => {
  const stub = { render: () => null }
  return { HintButton: stub, ConfirmDialog: stub, PasswordDialog: stub, UserPermissionsEditor: stub }
})
let unmount = () => {}
let host: HTMLDivElement
async function settle() {
  await new Promise(resolve => setTimeout(resolve, 0))
  await nextTick()
}
async function mount() {
  host = document.createElement('div')
  document.body.append(host)
  const app = createApp(UserFormPage).use(createPinia())
  app.mount(host)
  unmount = () => app.unmount()
  await settle()
}
function change(input: HTMLInputElement | HTMLSelectElement, value: string) {
  input.value = value
  input.dispatchEvent(new Event(input instanceof HTMLSelectElement ? 'change' : 'input', { bubbles: true }))
}
async function save() {
  await nextTick()
  const button = host.querySelector<HTMLButtonElement>('.ufp-add')!
  expect(button.disabled).toBe(false)
  button.click()
  await settle()
}
beforeEach(() => {
  vi.resetAllMocks()
  fake.loadAdminUser.mockResolvedValue({ id: 7, name: 'Original User', first_name: 'User', last_name: 'Original', username: 'original', preset: 'worker', manager_id: 2, hire_date: '2026-01-02', termination_date: '2026-11-30' })
  fake.updateUser.mockResolvedValue(true)
  fake.updateManager.mockResolvedValue(true)
})
afterEach(() => { unmount(); document.body.replaceChildren() })

it('does not confirm a rejected manager update and retries the selected manager before confirming', async () => {
  fake.updateManager.mockResolvedValueOnce(false)
  await mount()
  const manager = host.querySelector<HTMLSelectElement>('select.ufp-select')!
  expect(Array.from(manager.options).slice(1).map(option => option.value)).toEqual(['2', '501'])
  change(manager, '501')
  await save()
  expect(host.querySelector('.ufp-ok')).toBeNull()
  expect(fake.updateManager).toHaveBeenLastCalledWith(7, 501)
  await save()
  expect(fake.updateManager).toHaveBeenCalledTimes(2)
  expect(fake.updateManager).toHaveBeenLastCalledWith(7, 501)
  expect(host.querySelector('.ufp-ok')).not.toBeNull()
  await save()
  expect(fake.updateManager).toHaveBeenCalledTimes(2)
})

it('sends null for a cleared employment date and omits unchanged dates on later saves', async () => {
  await mount()
  const dates = host.querySelectorAll<HTMLInputElement>('input[type=date]')
  change(dates[0]!, '')
  await save()
  expect(fake.updateUser).toHaveBeenLastCalledWith(7, expect.objectContaining({ hire_date: null }))
  expect(fake.updateUser.mock.calls[0]![1]).not.toHaveProperty('termination_date')
  change(dates[1]!, '')
  await save()
  expect(fake.updateUser).toHaveBeenLastCalledWith(7, expect.objectContaining({ termination_date: null }))
  expect(fake.updateUser.mock.calls[1]![1]).not.toHaveProperty('hire_date')
})
