import { describe, it, expect } from 'vitest'
import { mount } from '@vue/test-utils'
import { ElCheckboxGroup, ElRadioGroup } from 'element-plus'
import BuilderMenuForm from '../BuilderMenuForm.vue'
import { menu, form } from './builderMenu.fixture.js'

describe('BuilderMenuForm', () => {
  it('载荷类型整卡可选并向上抛出选择', async () => {
    const wrapper = mount(BuilderMenuForm, { props: { menu, form, selected: '', canDanger: true } })
    const cards = wrapper.findAll('.payload-card')
    const card = cards.find((c) => c.text().includes('Windows EXE'))
    expect(card).toBeTruthy()
    await card.trigger('click')
    expect(wrapper.emitted('select')[0]).toEqual(['exe'])
  })

  it('选中载荷卡片高亮并可被键盘识别', () => {
    const wrapper = mount(BuilderMenuForm, { props: { menu, form, selected: 'exe' } })
    const card = wrapper.findAll('.payload-card').find((c) => c.text().includes('Windows EXE'))
    expect(card.classes()).toContain('is-selected')
    expect(card.attributes('aria-pressed')).toBe('true')
  })

  it('不可用载荷置灰并展示原因', () => {
    const wrapper = mount(BuilderMenuForm, { props: { menu, form } })
    const shellcode = wrapper.findAll('.payload-card').find((c) => c.text().includes('Shellcode'))
    expect(shellcode.attributes('disabled')).toBeDefined()
    expect(shellcode.text()).toContain('需要危险操作权限')
    expect(wrapper.text()).toContain('工具链缺少 upx')
  })

  it('编译选项变化时发出 update:compileOptions', () => {
    const wrapper = mount(BuilderMenuForm, { props: { menu, form } })
    const group = wrapper.findComponent(ElCheckboxGroup)
    group.vm.$emit('update:modelValue', ['upx'])
    expect(wrapper.emitted('update:compileOptions')[0]).toEqual([['upx']])
  })
})

describe('BuilderMenuForm 互斥单选组', () => {
  it('互斥组渲染成单选且普通选项仍是复选', () => {
    const wrapper = mount(BuilderMenuForm, { props: { menu, form } })
    const radios = wrapper.findAll('.el-radio')
    expect(radios.length).toBe(2)
    expect(wrapper.text()).toContain('文件传输·HTTP')
    // 互斥组的选项不出现在复选框组里。
    const group = wrapper.findComponent(ElCheckboxGroup)
    expect(group.findAll('.el-checkbox').length).toBe(2)
  })

  it('选中互斥组的一项时取消同组其它项', async () => {
    const wrapper = mount(BuilderMenuForm, { props: { menu, form: { ...form, compileOptions: ['file_transport_ws'] } } })
    const radioGroup = wrapper.findComponent(ElRadioGroup)
    radioGroup.vm.$emit('update:modelValue', 'file_transport_http')
    const emitted = wrapper.emitted('update:compileOptions')
    expect(emitted[emitted.length - 1][0]).toEqual(['file_transport_http'])
  })
})
