import { test } from 'node:test'
import assert from 'node:assert/strict'

import { REASON, classifyBatch, cleanMisaGroups, type ClassifyInput } from './autoIntake.ts'
import type { MisaGroupSeed, MisaOrderStatus } from './misaBranch.ts'
import type { OrderRow } from '../types.ts'

const key = (r: OrderRow): string => r.po

function row(over: Partial<OrderRow>): OrderRow {
  return {
    fileName: 'a.pdf', sourceId: '', page: '', system: 'Lotte', maKhachHang: '',
    po: 'PO-1', resultKey: '', maVanDon: '', donGia: '', status: '', statusKind: 'done',
    excelRows: [9], jitPeriod: '', driveUrl: '', priceMismatchCount: 0,
    priceMismatchDetails: [], shipTo: '', entryDate: '', cancelDate: '',
    totalWeightKg: '', totalPackages: 0, totalQty: 0,
    ...over,
  } as OrderRow
}

const seed = (po: string): MisaGroupSeed => ({ key: po, po, system: 'Lotte', customerCode: '', shipTo: '', excelRows: [9] })
const st = (k: string, status: MisaOrderStatus['status']): MisaOrderStatus => ({ key: k, po: k, branch: '', status, message: '' })

function input(over: Partial<ClassifyInput>): ClassifyInput {
  return {
    rows: [row({})], groupKey: key, fileByName: { 'a.pdf': 'C:/b/a.pdf' },
    zaloOk: { 'PO-1': true }, misaOrders: { 'PO-1': st('PO-1', 'ok') },
    noBranchKeys: [], noExcelRowKeys: [], tmdtFiles: [],
    ...over,
  }
}

test('cleanMisaGroups: drops group with any warning row', () => {
  const rows = [
    row({ po: 'A' }), row({ po: 'A', statusKind: 'warning' }),
    row({ po: 'B' }), row({ po: 'B' }),
  ]
  assert.deepEqual(cleanMisaGroups([seed('A'), seed('B')], rows, key).map((s) => s.key), ['B'])
})

test('classifyBatch: all done, zalo ok, misa ok → no items', () => {
  assert.deepEqual(classifyBatch(input({})), [])
})

test('classifyBatch: misa exists counts as success', () => {
  assert.deepEqual(classifyBatch(input({ misaOrders: { 'PO-1': st('PO-1', 'exists') } })), [])
})

test('classifyBatch: warning group gets warning and still zalo reason when unsent', () => {
  const r = classifyBatch(input({ rows: [row({ statusKind: 'warning' })], zaloOk: {}, misaOrders: {} }))
  assert.deepEqual(r, [
    { file: 'C:/b/a.pdf', po: 'PO-1', reason: REASON.warning },
    { file: 'C:/b/a.pdf', po: 'PO-1', reason: REASON.zalo },
  ])
})

test('classifyBatch: pushed group without status is misa failure', () => {
  const r = classifyBatch(input({ misaOrders: {}, zaloOk: {} }))
  assert.deepEqual(r.map((i) => i.reason), [REASON.misa, REASON.zalo])
  const r2 = classifyBatch(input({ misaOrders: { 'PO-1': st('PO-1', 'failed') } }))
  assert.deepEqual(r2.map((i) => i.reason), [REASON.misa, REASON.zaloSent])
})

test('classifyBatch: missing zalo result counts as not sent', () => {
  const r = classifyBatch(input({ zaloOk: {} }))
  assert.deepEqual(r, [{ file: 'C:/b/a.pdf', po: 'PO-1', reason: REASON.zalo }])
  assert.equal(classifyBatch(input({ zaloOk: { 'PO-1': false } })).length, 1)
})

test('classifyBatch: no branch and no excel rows reasons', () => {
  const rows = [row({ po: 'A', fileName: 'a.pdf' }), row({ po: 'B', fileName: 'b.pdf' })]
  const r = classifyBatch(input({
    rows, fileByName: { 'a.pdf': 'C:/b/a.pdf', 'b.pdf': 'C:/b/b.pdf' },
    zaloOk: { A: true, B: true }, misaOrders: {},
    noBranchKeys: ['A'], noExcelRowKeys: ['B'],
  }))
  assert.deepEqual(r, [
    { file: 'C:/b/a.pdf', po: 'A', reason: REASON.noBranch },
    { file: 'C:/b/a.pdf', po: 'A', reason: REASON.zaloSent },
    { file: 'C:/b/b.pdf', po: 'B', reason: REASON.noExcelRows },
    { file: 'C:/b/b.pdf', po: 'B', reason: REASON.zaloSent },
  ])
})

test('classifyBatch: failed file row maps to its file path via fileByName', () => {
  const r = classifyBatch(input({
    rows: [row({ po: '', fileName: 'bad.pdf', statusKind: 'failed' })],
    fileByName: { 'bad.pdf': 'C:/b/bad.pdf' }, zaloOk: {}, misaOrders: {},
  }))
  assert.deepEqual(r, [{ file: 'C:/b/bad.pdf', po: '', reason: REASON.failed }])
})

test('classifyBatch: processing row counts as failed', () => {
  const rows = [row({ statusKind: 'done' }), row({ statusKind: 'processing' })]
  assert.deepEqual(classifyBatch(input({ rows })).map((i) => i.reason), [REASON.failed, REASON.zaloSent])
  const r = classifyBatch(input({ rows: [row({ statusKind: '' })], zaloOk: {} }))
  assert.deepEqual(r.map((i) => i.reason), [REASON.failed, REASON.zalo])
})

test('classifyBatch: all-failed group gets no zalo reason', () => {
  const r = classifyBatch(input({ rows: [row({ statusKind: 'failed' })], zaloOk: {} }))
  assert.deepEqual(r.map((i) => i.reason), [REASON.failed])
  const mixed = classifyBatch(input({ rows: [row({ statusKind: 'failed' }), row({ statusKind: 'done' })], zaloOk: {} }))
  assert.deepEqual(mixed.map((i) => i.reason), [REASON.failed, REASON.zalo])
})

test('classifyBatch: file missing from fileByName falls back to fileName', () => {
  const r = classifyBatch(input({ fileByName: {}, misaOrders: {}, zaloOk: {} }))
  assert.deepEqual(r.map((i) => i.file), ['a.pdf', 'a.pdf'])
})

test('classifyBatch: TMĐT files listed with tmdt reason, last, no duplicates', () => {
  const r = classifyBatch(input({
    rows: [row({ statusKind: 'failed' }), row({ statusKind: 'failed' })], zaloOk: {},
    tmdtFiles: ['C:/b/t.xlsx'],
  }))
  assert.deepEqual(r, [
    { file: 'C:/b/a.pdf', po: 'PO-1', reason: REASON.failed },
    { file: 'C:/b/t.xlsx', po: '', reason: REASON.tmdt },
  ])
})

test('classifyBatch: nhóm có lý do khác mà Zalo đã gửi → thêm lý do đừng gửi lại, đứng sau', () => {
  const r = classifyBatch(input({ rows: [row({ statusKind: 'warning' })], zaloOk: { 'PO-1': true }, misaOrders: {} }))
  assert.deepEqual(r, [
    { file: 'C:/b/a.pdf', po: 'PO-1', reason: REASON.warning },
    { file: 'C:/b/a.pdf', po: 'PO-1', reason: REASON.zaloSentSystemPrice },
  ])
  assert.equal(REASON.zaloSentSystemPrice, 'đã gửi Zalo (giá hệ thống) — đừng gửi lại')
})

test('classifyBatch: đơn đúng giá lỗi MISA đã gửi Zalo → không gắn chữ "giá hệ thống"', () => {
  const r = classifyBatch(input({ misaOrders: { 'PO-1': st('PO-1', 'held') }, zaloOk: { 'PO-1': true } }))
  assert.deepEqual(r.map((i) => i.reason), [REASON.misa, REASON.zaloSent])
  assert.equal(REASON.zaloSent, 'đã gửi Zalo — đừng gửi lại')
})

test('classifyBatch: nhóm sạch đã gửi Zalo → không có mục zaloSent', () => {
  assert.deepEqual(classifyBatch(input({ zaloOk: { 'PO-1': true } })), [])
})

test('classifyBatch: Zalo chưa gửi → không có lý do zaloSent', () => {
  for (const zaloOk of [{}, { 'PO-1': false }]) {
    const r = classifyBatch(input({ rows: [row({ statusKind: 'warning' })], zaloOk, misaOrders: {} }))
    assert.deepEqual(r.map((i) => i.reason), [REASON.warning, REASON.zalo])
  }
})
