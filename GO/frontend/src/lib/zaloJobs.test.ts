import { strict as assert } from 'node:assert'
import { test } from 'node:test'
import { buildZaloJobs } from './zaloJobs.ts'
import {
  buildPriceBasisForPO,
  buildZaloMessageForJITFile,
  buildZaloMessageForPO,
  buildZaloMessageForTMDTShop,
} from './zaloMessage.ts'
import type { OrderRow } from '../types.ts'

function row(over: Partial<OrderRow>): OrderRow {
  return {
    fileName: 'file.xlsx',
    sourceId: '',
    page: '',
    system: 'BigC',
    maKhachHang: 'MNBIGC01',
    po: 'PO1',
    resultKey: '',
    maVanDon: '',
    donGia: '0',
    status: '',
    statusKind: 'done',
    excelRows: [],
    jitPeriod: '',
    driveUrl: '',
    priceMismatchCount: 0,
    priceMismatchDetails: [],
    shipTo: '',
    entryDate: '',
    cancelDate: '',
    totalWeightKg: '0 kg',
    totalPackages: 0,
    totalQty: 0,
    skus: [],
    totalOrders: 0,
    promoItems: [],
    ...over,
  }
}

const emptyCtx = { resolvedChoice: {}, receivedAt: {}, jitPeriodBySource: {} }

test('buildZaloJobs: PO group message equals buildZaloMessageForPO', () => {
  const rows = [row({ po: 'PO1' }), row({ po: 'PO1', maKhachHang: 'MNOTHER' }), row({ po: 'PO2' })]
  const ctx = { ...emptyCtx, receivedAt: { 0: '01/12/2026 08:00' } }
  const jobs = buildZaloJobs(rows, ['PO1'], ctx)
  assert.equal(jobs.length, 1)
  const groupRows = [rows[0], rows[1]]
  assert.equal(
    jobs[0].message,
    buildZaloMessageForPO(groupRows, '01/12/2026 08:00', buildPriceBasisForPO(rows, [0, 1], {})),
  )
  assert.equal(jobs[0].po, 'PO1')
  assert.equal(jobs[0].system, 'BigC')
  assert.equal(jobs[0].displayLabel, '')
})

test('buildZaloJobs: JIT job uses fileName as displayLabel and sourceId as po', () => {
  const rows = [
    row({ system: 'JIT-CHOICE', sourceId: 'hash123', po: 'P-A', fileName: 'jit.pdf', jitPeriod: 'sáng' }),
    row({ system: 'JIT-CHOICE', sourceId: 'hash123', po: 'P-B', fileName: 'jit.pdf', jitPeriod: 'sáng' }),
  ]
  const jobs = buildZaloJobs(rows, ['hash123'], { ...emptyCtx, jitPeriodBySource: { hash123: 'chiều' } })
  assert.equal(jobs[0].po, 'hash123')
  assert.equal(jobs[0].displayLabel, 'jit.pdf')
  assert.equal(jobs[0].message, buildZaloMessageForJITFile(rows, 'chiều', ''))
})

test('buildZaloJobs: TMĐT job uses shop as displayLabel', () => {
  const rows = [
    row({ system: 'TMDT', sourceId: 'tmdt|Blue Việt Nam', po: '', entryDate: '25/08/2026', totalOrders: 3 }),
  ]
  const jobs = buildZaloJobs(rows, ['tmdt|Blue Việt Nam'], emptyCtx)
  assert.equal(jobs[0].displayLabel, 'Blue Việt Nam')
  assert.equal(jobs[0].message, buildZaloMessageForTMDTShop(rows, ''))
})

test('buildZaloJobs: customerCode comes from first row of group', () => {
  const rows = [row({ po: 'PO1', maKhachHang: 'MBFIRST' }), row({ po: 'PO1', maKhachHang: 'MNSECOND' })]
  const jobs = buildZaloJobs(rows, ['PO1'], emptyCtx)
  assert.equal(jobs[0].customerCode, 'MBFIRST')
})
