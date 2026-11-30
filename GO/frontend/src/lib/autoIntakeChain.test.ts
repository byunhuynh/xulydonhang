import { test } from 'node:test'
import assert from 'node:assert/strict'

import {
  buildMisaJobs,
  fileByName,
  filesWithoutRows,
  fillMissingAsFailed,
  heldRetryJobs,
  intakeReady,
  selectZaloKeys,
  shouldRunBatchNow,
  zaloWaitTimeoutMs,
  type ReadyInput,
} from './autoIntakeChain.ts'
import { REASON } from './autoIntake.ts'
import type { MisaGroupSeed } from './misaBranch.ts'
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

test('fileByName: tên gốc → đường dẫn, tách cả \\ lẫn /', () => {
  assert.deepEqual(
    fileByName(['C:\\đơn hàng\\Outlook\\2026-11-30\\101010_a.pdf', 'D:/x/b.xlsx', 'c.txt']),
    { '101010_a.pdf': 'C:\\đơn hàng\\Outlook\\2026-11-30\\101010_a.pdf', 'b.xlsx': 'D:/x/b.xlsx', 'c.txt': 'c.txt' },
  )
})

test('selectZaloKeys: khoá duy nhất theo thứ tự xuất hiện, bỏ nhóm toàn dòng lỗi', () => {
  const rows = [
    row({ po: 'A' }),
    row({ po: 'B', statusKind: 'failed' }),
    row({ po: 'A', statusKind: 'warning' }),
    row({ po: 'C', statusKind: 'failed' }),
    row({ po: 'C', statusKind: 'done' }),
    row({ po: 'D', statusKind: 'warning' }),
  ]
  assert.deepEqual(selectZaloKeys(rows, key), ['A', 'C', 'D'])
})

test('selectZaloKeys: không có dòng → rỗng', () => {
  assert.deepEqual(selectZaloKeys([], key), [])
})

const seed = (k: string, rows: number[] = [9]): MisaGroupSeed => ({
  key: k, po: `po-${k}`, system: 'Lotte', customerCode: 'MN1', shipTo: '', excelRows: rows,
})

test('buildMisaJobs: job đúng dạng modal, nhóm không nhánh vào noBranchKeys', () => {
  const out = buildMisaJobs(
    [seed('A', [3, 4]), seed('B'), seed('C')],
    [
      { key: 'lotte_mn', label: 'Lotte MN', branch: 'ha_thanh' },
      { key: 'lotte_mb', label: 'Lotte MB', branch: '' },
      // thiếu info → routeKey rơi về system, branch rỗng
    ],
  )
  assert.deepEqual(out.jobs, [
    { key: 'A', po: 'po-A', routeKey: 'lotte_mn', branch: 'ha_thanh', excelRows: [3, 4] },
  ])
  assert.deepEqual(out.noBranchKeys, ['B', 'C'])
})

test('buildMisaJobs: không có seed → không job', () => {
  assert.deepEqual(buildMisaJobs([], []), { jobs: [], noBranchKeys: [] })
})

test('heldRetryJobs: chỉ đẩy lại đơn held, bỏ đơn đã tồn tại / lỗi / đã ghi', () => {
  const job = (k: string) => ({ key: k, po: k, routeKey: 'r', branch: 'ha_thanh', excelRows: [1] })
  const jobs = [job('EMART'), job('SATRA1'), job('SATRA2'), job('X'), job('Y')]
  const out = heldRetryJobs(jobs, {
    EMART: { status: 'exists' },
    SATRA1: { status: 'held' },
    SATRA2: { status: 'held' },
    X: { status: 'invalid' },
    // Y: không có trạng thái → không đoán, không đẩy lại
  })
  assert.deepEqual(out.map((j) => j.key), ['SATRA1', 'SATRA2'])
})

test('fillMissingAsFailed: file chưa có mục nào nhận lý do lỗi xử lý, giữ mục cũ', () => {
  const items = [{ file: 'C:/b/a.pdf', po: 'P', reason: REASON.zalo }]
  assert.deepEqual(fillMissingAsFailed(['C:/b/a.pdf', 'C:/b/b.pdf'], items), [
    { file: 'C:/b/a.pdf', po: 'P', reason: REASON.zalo },
    { file: 'C:/b/b.pdf', po: '', reason: REASON.failed },
  ])
})

const readyBase: ReadyInput = {
  enabled: true, locked: false, tableOrigin: 'empty', isProcessing: false, isPushing: false,
  zaloSending: false, misaModalOpen: false, settingsOpen: false, tmdtMissingOpen: false,
  tmdtRangeOpen: false, autoRunning: false,
}

test('intakeReady: mọi điều kiện thoả → true; auto/released cũng chạy được', () => {
  assert.equal(intakeReady(readyBase), true)
  assert.equal(intakeReady({ ...readyBase, tableOrigin: 'auto' }), true)
  assert.equal(intakeReady({ ...readyBase, tableOrigin: 'released' }), true)
})

test('intakeReady: bất kỳ điều kiện chặn nào → false', () => {
  const blockers: Partial<ReadyInput>[] = [
    { enabled: false }, { locked: true }, { tableOrigin: 'manual' }, { isProcessing: true }, { isPushing: true },
    { zaloSending: true }, { misaModalOpen: true }, { settingsOpen: true },
    { tmdtMissingOpen: true }, { tmdtRangeOpen: true }, { autoRunning: true },
  ]
  for (const b of blockers) assert.equal(intakeReady({ ...readyBase, ...b }), false, JSON.stringify(b))
})

test('shouldRunBatchNow: lô đã tải thì chạy cả khi vừa tắt tự động, nhưng chờ khi UI bận', () => {
  assert.equal(shouldRunBatchNow(readyBase), true)
  assert.equal(shouldRunBatchNow({ ...readyBase, enabled: false }), true)
  assert.equal(shouldRunBatchNow({ ...readyBase, tableOrigin: 'released' }), true)
  const busy: Partial<ReadyInput>[] = [
    { locked: true }, { tableOrigin: 'manual' }, { isProcessing: true }, { isPushing: true }, { zaloSending: true },
    { misaModalOpen: true }, { settingsOpen: true }, { tmdtMissingOpen: true },
    { tmdtRangeOpen: true }, { autoRunning: true },
  ]
  for (const b of busy) assert.equal(shouldRunBatchNow({ ...readyBase, ...b }), false, JSON.stringify(b))
})

test('filesWithoutRows: file không ra dòng nào → lỗi xử lý; file có dòng thì bỏ qua', () => {
  const rows = [row({ fileName: 'a.pdf' }), row({ fileName: 'c.pdf', statusKind: 'failed' })]
  assert.deepEqual(filesWithoutRows(['C:\\o\\a.pdf', 'C:\\o\\b.pdf', 'D:/o/c.pdf'], rows), [
    { file: 'C:\\o\\b.pdf', po: '', reason: REASON.failed },
  ])
  assert.deepEqual(filesWithoutRows(['x.pdf'], []), [{ file: 'x.pdf', po: '', reason: REASON.failed }])
})

test('intakeReady/shouldRunBatchNow: giấy phép khoá → không quét, không chạy lô', () => {
  assert.equal(intakeReady({ ...readyBase, locked: true }), false)
  assert.equal(shouldRunBatchNow({ ...readyBase, locked: true }), false)
  assert.equal(shouldRunBatchNow({ ...readyBase, locked: true, enabled: false }), false)
})

test('zaloWaitTimeoutMs: tối thiểu 30 phút, lô lớn thì jobs × 2 × 90 s + 5 phút', () => {
  const min = 30 * 60 * 1000
  assert.equal(zaloWaitTimeoutMs(0), min)
  assert.equal(zaloWaitTimeoutMs(1), min)
  assert.equal(zaloWaitTimeoutMs(8), min) // 8×180 s + 5 phút = 29 phút < 30
  assert.equal(zaloWaitTimeoutMs(9), 9 * 180 * 1000 + 5 * 60 * 1000) // 32 phút
  assert.equal(zaloWaitTimeoutMs(40), 125 * 60 * 1000)
})
