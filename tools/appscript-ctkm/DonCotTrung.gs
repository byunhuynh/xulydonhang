/**
 * DỌN CỘT CTKM TRÙNG trên tab giá.
 *
 * Dán file này vào CÙNG dự án Apps Script với NhapCTKM.gs (Tệp → + → Tập lệnh,
 * đặt tên DonCotTrung). Menu "CTKM" sẽ có thêm:
 *   - Dọn cột trùng: XEM TRƯỚC   → chỉ báo sẽ làm gì, không sửa gì.
 *   - Dọn cột trùng: THỰC HIỆN   → gộp ô, đổi tiêu đề, xoá cột; ghi từng thay đổi vào LOG_CTKM.
 *
 * Mỗi việc trong DON_COT_PLAN:
 *   tab    : tên tab trong CFG.TABS (BIGC, KINGFOOD, ...)
 *   vao    : tiêu đề cột GIỮ LẠI
 *   gop    : các cột chuyển ô sang cột "vao" rồi XOÁ
 *   doiTen : (tuỳ chọn) tiêu đề mới cho cột giữ lại
 * Tiêu đề so khớp bỏ qua khác biệt xuống dòng / dấu cách. "\n" = xuống dòng trong ô.
 *
 * An toàn:
 *   - Ô ở cột bị gộp mà cột giữ lại đang trống → chuyển sang.
 *   - Hai ô cùng nghĩa (vd "Giảm 40%" = "Giảm 40%") → giữ ô của cột giữ lại.
 *   - Hai ô KHÁC nội dung → bỏ qua CẢ việc đó (không sửa gì), báo để bạn sửa tay.
 *   - Không tìm thấy cột, hoặc tìm thấy 2 cột cùng tiêu đề → bỏ qua việc đó.
 */
const DON_COT_PLAN = [
  // KINGFOOD: cột "01/01-31/12" sinh ra do file gõ nhầm năm → app áp cả năm. Ô giống hệt cột 01/01-30/01.
  { tab: 'KINGFOOD', vao: 'KFM\n01/01-30/01', gop: ['KFM\n01/01-31/12'] },

  // BIGC: khối C703 (14/01-10/02) bị file ghi lẫn C701 / C626.
  { tab: 'BIGC', vao: 'C703\n14/01-10/02', gop: ['C701\n14/01-10/02', 'C626\n14/01-10/02'] },

  // BIGC: khối C702 bị ghi thành C701 → giữ cột C701 (nhiều ô hơn), gộp cột C702 vào, đổi tên thành C702.
  { tab: 'BIGC', vao: 'C701\n31/12-31/12', gop: ['C702\n31/12-31/12'], doiTen: 'C702\n31/12-31/12' },
  { tab: 'BIGC', vao: 'C701\n01/01-27/01', gop: ['C702\n01/01-27/01'], doiTen: 'C702\n01/01-27/01' },

  // Cột C701 14/12-31/12 (có từ trước) trùng 9 ô với C701 17/12-31/12. Bạn tự chọn giữ cột nào rồi
  // bỏ dấu // ở MỘT trong hai dòng dưới:
  // { tab: 'BIGC', vao: 'C701\n17/12-31/12', gop: ['C701\n14/12-31/12'] },
  // { tab: 'BIGC', vao: 'C701\n14/12-31/12', gop: ['C701\n17/12-31/12'] },

  // ── BƯỚC 2: gộp cặp cột bị tách đôi qua năm thành 1 cột "dd/12-dd/01". ──
  // CHỈ bỏ dấu // khi MỌI máy đã cài bản app mới (từ 22/12/2026) — bản cũ không hiểu
  // "17/12-13/01" và sẽ bỏ sót KM của cả cột. Chạy sau khi các việc phía trên đã xong.
  // { tab: 'BIGC', vao: 'C701\n17/12-31/12', gop: ['C701\n01/01-13/01'], doiTen: 'C701\n17/12-13/01' },
  // { tab: 'BIGC', vao: 'C702\n01/01-27/01', gop: ['C702\n31/12-31/12'], doiTen: 'C702\n31/12-27/01' },
  // { tab: 'COOP', vao: 'CNMS 2+3\n01/01-20/01', gop: ['CNMS 2+3\n24/12-31/12'], doiTen: 'CNMS 2+3\n24/12-20/01' },
  // { tab: 'COOP', vao: 'CNMS 53+1\n09/12-31/12', gop: ['CNMS 53+1\n01/01-06/01'], doiTen: 'CNMS 53+1\n09/12-06/01' },
  // { tab: 'KINGFOOD', vao: 'KFM\n01/01-27/01', gop: ['KFM\n29/12-31/12'], doiTen: 'KFM\n29/12-27/01' },
];

function menuDonCotXemTruoc() { donCot_(false); }
function menuDonCotThucHien() { donCot_(true); }

function headerNorm_(h) { return normText_(h).replace(/\s*\/\s*/g, '/').replace(/\s*-\s*/g, '-').toUpperCase(); }

/**
 * Hàm thuần: tính việc cần làm cho 1 mục kế hoạch trên mảng giá trị của tab (getDisplayValues).
 * Trả về { error } hoặc { target, sources, moves:[{row, from, value}], same, conflicts:[...] }.
 * row/cột đều 0-based.
 */
function planDonCot_(values, op) {
  const header = (values[0] || []).map(function (h) { return String(h == null ? '' : h); });
  const findOne = function (title) {
    const want = headerNorm_(title);
    const hits = [];
    header.forEach(function (h, i) { if (i >= CFG.FIRST_CAMPAIGN_COL_MIN && headerNorm_(h) === want) hits.push(i); });
    return hits;
  };
  const t = findOne(op.vao);
  if (t.length !== 1) return { error: (t.length ? 'Có ' + t.length + ' cột' : 'Không thấy cột') + ' "' + normText_(op.vao) + '"' };
  const target = t[0];
  const sources = [];
  for (let i = 0; i < op.gop.length; i++) {
    const s = findOne(op.gop[i]);
    if (s.length !== 1) return { error: (s.length ? 'Có ' + s.length + ' cột' : 'Không thấy cột') + ' "' + normText_(op.gop[i]) + '"' };
    if (s[0] === target || sources.indexOf(s[0]) >= 0) return { error: 'Cột "' + normText_(op.gop[i]) + '" bị lặp trong kế hoạch' };
    sources.push(s[0]);
  }
  const moves = [], conflicts = [];
  let same = 0;
  for (let r = 1; r < values.length; r++) {
    let cur = normText_(values[r][target]);
    sources.forEach(function (c) {
      const v = normText_(values[r][c]);
      if (!v) return;
      if (!cur) { moves.push({ row: r, from: c, value: v }); cur = v; }
      else if (samePromo_(cur, v)) same++;
      else conflicts.push({ row: r, code: normText_(values[r][1]), col: c, value: v, keep: cur });
    });
  }
  return { target: target, sources: sources, moves: moves, same: same, conflicts: conflicts };
}

function donCot_(apply) {
  const ui = SpreadsheetApp.getUi();
  const ss = SpreadsheetApp.getActive();
  const tabNames = DON_COT_PLAN.map(function (op) { return op.tab; }).filter(function (t, i, a) { return a.indexOf(t) === i; });
  const bad = tabNames.filter(function (t) { return !CFG.TABS[t]; });
  if (bad.length) { ui.alert('Không có tab trong CFG.TABS: ' + bad.join(', ')); return; }

  const byGid = {};
  ss.getSheets().forEach(function (sh) { byGid[sh.getSheetId()] = sh; });

  // Xem trước: chạy kế hoạch trên bản sao giá trị (mô phỏng cả việc xoá cột của các mục trước).
  const report = [], log = [], stamp = new Date();
  const lock = apply ? LockService.getDocumentLock() : null;
  if (lock) lock.waitLock(30000);
  try {
    const sheets = {}, data = {};
    tabNames.forEach(function (t) {
      const sh = byGid[CFG.TABS[t]];
      if (sh) { sheets[t] = sh; data[t] = withRetry_(function () { return sh.getDataRange().getDisplayValues(); }); }
    });

    if (apply) {
      const ok = ui.alert('Dọn cột trùng', 'Sẽ gộp ô, đổi tiêu đề và XOÁ cột theo DON_COT_PLAN (' + DON_COT_PLAN.length +
        ' việc). Mỗi thay đổi ghi vào ' + CFG.LOG_SHEET + '.\nNên chạy "XEM TRƯỚC" trước. Tiếp tục?', ui.ButtonSet.YES_NO);
      if (ok !== ui.Button.YES) return;
    }

    DON_COT_PLAN.forEach(function (op, n) {
      const name = (n + 1) + '. ' + op.tab + ': giữ "' + normText_(op.vao) + '"';
      const sh = sheets[op.tab], values = data[op.tab];
      if (!sh) { report.push('✗ ' + name + ' — không thấy tab (gid ' + CFG.TABS[op.tab] + ')'); return; }
      const p = planDonCot_(values, op);
      if (p.error) { report.push('✗ ' + name + ' — BỎ QUA: ' + p.error); return; }
      if (p.conflicts.length) {
        report.push('✗ ' + name + ' — BỎ QUA, ' + p.conflicts.length + ' ô khác nội dung:\n' + p.conflicts.slice(0, 8).map(function (c) {
          return '     ' + c.code + ' (dòng ' + (c.row + 1) + '): "' + c.value + '" ≠ "' + c.keep + '"';
        }).join('\n'));
        return;
      }
      const sheetName = sh.getName();
      report.push('✓ ' + name + ' ← gộp ' + p.sources.map(function (c) { return a1_(1, c + 1).replace(/\d+$/, '') + ' "' + normText_(values[0][c]) + '"'; }).join(', ') +
        ': chuyển ' + p.moves.length + ' ô, ' + p.same + ' ô đã trùng' + (op.doiTen ? ', đổi tên thành "' + normText_(op.doiTen) + '"' : '') +
        ', xoá ' + p.sources.length + ' cột');

      if (apply) {
        const src = op.tab + ' (' + sheetName + ') — dọn cột trùng';
        p.moves.forEach(function (m) {
          sh.getRange(m.row + 1, p.target + 1).setNumberFormat('@').setValue(m.value);
          log.push([stamp, op.tab, a1_(m.row + 1, p.target + 1), '', m.value, 'Dọn cột: chuyển ô từ ' + a1_(m.row + 1, m.from + 1), src]);
        });
        if (op.doiTen) {
          sh.getRange(1, p.target + 1).setValue(op.doiTen);
          log.push([stamp, op.tab, a1_(1, p.target + 1), values[0][p.target], op.doiTen, 'Dọn cột: đổi tiêu đề', src]);
        }
        p.sources.slice().sort(function (a, b) { return b - a; }).forEach(function (c) {
          const filled = values.filter(function (row, r) { return r > 0 && normText_(row[c]); }).length;
          log.push([stamp, op.tab, a1_(1, c + 1), values[0][c], '', 'Dọn cột: xoá cột (' + filled + ' ô đã gộp)', src]);
          sh.deleteColumn(c + 1);
        });
      }
      // Cập nhật bản sao để các mục sau tính đúng vị trí cột.
      p.moves.forEach(function (m) { values[m.row][p.target] = m.value; });
      if (op.doiTen) values[0][p.target] = op.doiTen;
      p.sources.slice().sort(function (a, b) { return b - a; }).forEach(function (c) { values.forEach(function (row) { row.splice(c, 1); }); });
    });
  } finally {
    if (log.length) appendLog_(log);
    if (apply) SpreadsheetApp.flush();
    if (lock) lock.releaseLock();
  }
  ui.alert(apply ? 'Đã dọn cột trùng' : 'XEM TRƯỚC — chưa sửa gì', report.join('\n\n') || 'DON_COT_PLAN trống.', ui.ButtonSet.OK);
}

if (typeof module !== 'undefined') module.exports = { planDonCot_, DON_COT_PLAN };
