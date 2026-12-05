import { describe, it, expect } from 'vitest'
import { buildProcessTree, processAncestorPids } from '@/api/normalize'

const row = (pid, ppid, name = 'proc') => ({ pid, ppid, name, user: 'u', arch: 'amd64', session: 1, path: '/x' })

describe('buildProcessTree', () => {
  it('按 PPID 建树：父进程不在快照内的条目作为根', () => {
    const tree = buildProcessTree([
      row(1, -1, 'init'),
      row(10, 1, 'child-a'),
      row(11, 1, 'child-b'),
      row(100, 10, 'grandchild')
    ])
    expect(tree.length).toBe(1)
    expect(tree[0].pid).toBe(1)
    expect(tree[0].children.map((c) => c.pid)).toEqual([10, 11])
    expect(tree[0].children[0].children.map((c) => c.pid)).toEqual([100])
  })

  it('同一父节点的子进程按 PID 升序', () => {
    const tree = buildProcessTree([row(1, -1), row(30, 1), row(20, 1), row(10, 1)])
    expect(tree[0].children.map((c) => c.pid)).toEqual([10, 20, 30])
  })

  it('孤儿（PPID 指向不存在的进程）作为根', () => {
    const tree = buildProcessTree([row(5, 999, 'orphan'), row(6, 5)])
    // 5 的父进程不在快照内 → 5 是根；6 的父进程在快照内 → 6 挂在 5 下。
    expect(tree.length).toBe(1)
    expect(tree[0].pid).toBe(5)
    expect(tree[0].children.map((c) => c.pid)).toEqual([6])
  })

  it('PPID 环不会丢条目也不会挂起', () => {
    const tree = buildProcessTree([row(1, 2, 'a'), row(2, 1, 'b'), row(3, -1, 'c')])
    const flat = []
    const walk = (items) => items.forEach((n) => { flat.push(n.pid); walk(n.children) })
    walk(tree)
    expect(flat.sort()).toEqual([1, 2, 3])
  })

  it('空快照产出空树', () => {
    expect(buildProcessTree([])).toEqual([])
    expect(buildProcessTree(null)).toEqual([])
  })

  it('节点保留原始行数据', () => {
    const tree = buildProcessTree([row(1, -1, 'init')])
    expect(tree[0].row.name).toBe('init')
    expect(tree[0].user).toBe('u')
  })
})

describe('processAncestorPids', () => {
  it('返回自身与逐级祖先', () => {
    const chain = processAncestorPids([row(1, -1), row(10, 1), row(100, 10)], 100)
    expect(Array.from(chain).sort()).toEqual(['1', '10', '100'])
  })

  it('父进程不在快照内时链到自身为止', () => {
    const chain = processAncestorPids([row(10, 999)], 10)
    expect(Array.from(chain)).toEqual(['10'])
  })

  it('PID 不存在时返回空集合', () => {
    expect(processAncestorPids([row(1, -1)], 999).size).toBe(0)
  })

  it('环保护：不会死循环', () => {
    const chain = processAncestorPids([row(1, 2), row(2, 1)], 1)
    expect(chain.has('1')).toBe(true)
    expect(chain.size).toBeLessThanOrEqual(2)
  })
})
