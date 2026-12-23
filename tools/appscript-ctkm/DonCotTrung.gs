/**
 * DỌN CỘT CTKM TRÙNG trên tab giá.
 *
 * Dán file này vào CÙNG dự án Apps Script với NhapCTKM.gs (Tệp → + → Tập lệnh,
 * đặt tên DonCotTrung). Menu "CTKM" sẽ có thêm:
 *   - Dọn cột trùng: XEM TRƯỚC   → chỉ báo sẽ làm gì, không sửa gì.
 *   - Dọn cột trùng: THỰC HIỆN   → gộp ô, đổi tiêu đề, xoá cột; ghi từng thay đổi vào LOG_CTKM.
 *   - Dọn CTKM cũ theo thời gian... → xoá các cột CTKM năm cũ trong khoảng tự chọn (xem cuối file).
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
      else if (samePromo_(cur, v, op.tab)) same++;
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

// ═════════════════════════ DỌN CTKM CŨ THEO KHOẢNG THỜI GIAN ═════════════════════════
//
// Tiêu đề cột chỉ có ngày/tháng, KHÔNG có năm: cột "POST 2616 29/07-25/08" của 2026 sẽ được
// app áp lại vào 29/07/2027 nếu còn để trên tab. Vì vậy cuối năm cần xoá các cột cũ.
//
// Menu "Dọn CTKM cũ theo thời gian..." → nhập khoảng, vd "2-9" (tháng 2 → hết tháng 9) hoặc
// "15/02-20/09" (theo ngày) → xem trước → xác nhận.
//   - Chỉ xoá cột có ngày ĐẦU và ngày CUỐI cùng nằm trong khoảng (vd 2-9:
//     "21/01-24/02" GIỮ vì bắt đầu tháng 1; "23/09-20/10" GIỮ vì kết thúc tháng 10).
//     Gồm cả cột đang tắt (ngày viết cách nhau "01/05 30/06"). Cột không có ngày: không đụng.
//   - Không chạy khi hôm nay nằm trong khoảng (sẽ xoá nhầm CTKM đang chạy).
//   - Cột mà LOG_CTKM ghi là script tạo SAU cuối khoảng (vd tạo tháng 12 cho CTKM tháng 2 năm
//     sau) → GIỮ, coi là CTKM mới nhập.
//   - Trước khi xoá, mọi ô có nội dung được chép sang tab LUU_CTKM_CU (tab, tiêu đề, mã hàng,
//     nội dung) và mỗi cột xoá ghi 1 dòng vào LOG_CTKM.

const ARCHIVE_SHEET = 'LUU_CTKM_CU';
// Ngày viết cách nhau (cột tạm tắt). Bỏ qua ngày có năm ("15/1/2026") để không đọc nhầm.
const LOOSE_RANGE_RE = /(?:^|[^\d\/])(\d{1,2})\s*\/\s*(\d{1,2})(?!\s*\/\s*\d)\s*[-–\s]\s*(\d{1,2})\s*\/\s*(\d{1,2})(?!\s*\/\s*\d)/;

function menuDonCTKMCu() { donCTKMCu_(); }

const LAST_DAY = [0, 31, 29, 31, 30, 31, 30, 31, 31, 30, 31, 30, 31];
function md_(x) { return x.m * 100 + x.d; }

/**
 * Khoảng dọn do người dùng nhập → { s: {d,m}, e: {d,m}, text } ; sai / ngược chiều → null.
 *   "2-9", "T2-T9", "02 - 09"        → 01/02 đến hết 30/09
 *   "15/02-20/09", "15/2 - 20/9"      → đúng ngày đó
 *   "15/02-9", "2-20/09"              → trộn được: tháng = cả tháng (đầu tháng / cuối tháng)
 * Không có năm (tiêu đề cột cũng không có năm); không cho vắt qua năm.
 */
function parseCleanRange_(s) {
  const part = '\\s*(?:T\\s*)?(\\d{1,2})(?:\\s*\\/\\s*(\\d{1,2}))?\\s*';
  const m = String(s || '').match(new RegExp('^' + part + '(?:-|–|đến|den)' + part + '$', 'i'));
  if (!m) return null;
  const end = function (a, b, isEnd) {
    if (b === undefined) { // chỉ có tháng
      const mo = +a;
      return mo >= 1 && mo <= 12 ? { d: isEnd ? LAST_DAY[mo] : 1, m: mo } : null;
    }
    const d = +a, mo = +b;
    return mo >= 1 && mo <= 12 && d >= 1 && d <= LAST_DAY[mo] ? { d: d, m: mo } : null;
  };
  const st = end(m[1], m[2], false), en = end(m[3], m[4], true);
  if (!st || !en || md_(st) > md_(en)) return null;
  return { s: st, e: en, text: ddmm_(st) + '-' + ddmm_(en) };
}

/** Khoảng ngày của tiêu đề: cột đang chạy (dd/mm-dd/mm, đúng cách app đọc) hoặc cột tạm tắt. */
function anyHeaderRange_(h) {
  const r = headerRange_(h);
  if (r) return { s: r.s, e: r.e, parked: false };
  const m = String(h || '').match(LOOSE_RANGE_RE);
  if (!m) return null;
  const s = { d: +m[1], m: +m[2] }, e = { d: +m[3], m: +m[4] };
  if (s.m < 1 || s.m > 12 || e.m < 1 || e.m > 12 || s.d < 1 || s.d > 31 || e.d < 1 || e.d > 31) return null;
  return { s: s, e: e, parked: true };
}

/**
 * Mốc "cuối khoảng" của lần gần nhất đã qua: hôm nay 23/12/2026, khoảng 01/02-30/09 → 30/09/2026;
 * hôm nay 05/01/2027 → vẫn 30/09/2026. Hôm nay nằm trong khoảng → null (không chạy).
 */
function cutoffDate_(today, rg) {
  const t = md_(today);
  if (t >= md_(rg.s) && t <= md_(rg.e)) return null;
  const y = t > md_(rg.e) ? today.y : today.y - 1;
  const d = Math.min(rg.e.d, new Date(y, rg.e.m, 0).getDate()); // 29/02 năm không nhuận → 28/02
  return new Date(y, rg.e.m - 1, d, 23, 59, 59);
}

/** Dòng LOG_CTKM → { TAB: { 'tiêu đề cột': Date tạo gần nhất } } (cột do script tạo / đổi tên). */
function logCreatedAt_(rows) {
  const out = {};
  rows.forEach(function (r) {
    const action = String(r[5] || '');
    if (action !== 'Tạo cột' && action.indexOf('Dọn cột: đổi tiêu đề') !== 0) return;
    const tab = String(r[1] || ''), h = normText_(r[4]);
    const t = r[0] instanceof Date ? r[0] : new Date(r[0]);
    if (!tab || !h || isNaN(t)) return;
    const m = out[tab] = out[tab] || {};
    if (!m[h] || t > m[h]) m[h] = t;
  });
  return out;
}

/**
 * Hàm thuần: các cột CTKM của 1 tab nằm trọn trong khoảng rg (parseCleanRange_).
 * createdAt = { tiêu đề: Date } của tab đó; cutoff = cutoffDate_.
 * Trả { del: [{col, header, parked, filled}], keepNew: [{col, header, created}] } (cột 0-based).
 */
function planDonCu_(values, rg, createdAt, cutoff) {
  const header = values[0] || [];
  const del = [], keepNew = [];
  for (let c = CFG.FIRST_CAMPAIGN_COL_MIN; c < header.length; c++) {
    const h = String(header[c] == null ? '' : header[c]);
    const r = anyHeaderRange_(h);
    if (!r) continue;
    if (r.e.m < r.s.m || (r.e.m === r.s.m && r.e.d < r.s.d)) continue; // vắt qua năm
    if (md_(r.s) < md_(rg.s) || md_(r.e) > md_(rg.e)) continue;
    const created = createdAt && createdAt[normText_(h)];
    if (created && cutoff && created > cutoff) { keepNew.push({ col: c, header: h, created: created }); continue; }
    let filled = 0;
    for (let i = 1; i < values.length; i++) if (normText_((values[i] || [])[c])) filled++;
    del.push({ col: c, header: h, parked: r.parked, filled: filled });
  }
  return { del: del, keepNew: keepNew };
}

/** [cột 0-based] → [{start, count}] các đoạn liền nhau, từ PHẢI sang TRÁI (xoá không lệch vị trí). */
function columnRuns_(cols) {
  const s = cols.slice().sort(function (a, b) { return b - a; });
  const runs = [];
  s.forEach(function (c) {
    const last = runs[runs.length - 1];
    if (last && last.start === c + 1) { last.start = c; last.count++; } else runs.push({ start: c, count: 1 });
  });
  return runs;
}

function donCTKMCu_() {
  const ui = SpreadsheetApp.getUi();
  const ss = SpreadsheetApp.getActive();
  const today = todayYMD_();

  const resp = ui.prompt('Dọn CTKM cũ',
    'Xoá các cột CTKM có ngày đầu và ngày cuối cùng nằm trong khoảng nhập dưới đây\n' +
    '(của năm cũ), trên mọi tab giá. Sẽ cho xem trước, chưa xoá ngay.\n\n' +
    'Nhập khoảng thời gian, ví dụ:\n' +
    '   2-9            → từ 01/02 đến hết 30/09\n' +
    '   15/02-20/09    → đúng từ ngày đến ngày\n' +
    '   15/02-9        → từ 15/02 đến hết tháng 9', ui.ButtonSet.OK_CANCEL);
  if (resp.getSelectedButton() !== ui.Button.OK) return;
  const rg = parseCleanRange_(resp.getResponseText());
  if (!rg) { ui.alert('Khoảng thời gian không hợp lệ: "' + resp.getResponseText() + '".\nNhập dạng 2-9 hoặc 15/02-20/09 (ngày đầu trước ngày cuối, không vắt qua năm).'); return; }
  const cutoff = cutoffDate_(today, rg);
  if (!cutoff) { ui.alert('Hôm nay (' + ddmm_(today) + ') nằm trong khoảng ' + rg.text + ': sẽ xoá cả CTKM đang chạy. Không thực hiện.'); return; }
  const label = rg.text + ' năm ' + cutoff.getFullYear();

  // Đọc mọi tab giá trong 1 lần.
  const names = Object.keys(CFG.TABS);
  const gids = resolveTabGids_(ss, names);
  const read = readTabsByGid_(ss, gids);
  const logSh = ss.getSheetByName(CFG.LOG_SHEET);
  const created = logSh && logSh.getLastRow() >= 2
    ? logCreatedAt_(withRetry_(function () { return logSh.getRange(2, 1, logSh.getLastRow() - 1, 7).getValues(); })) : {};

  const plans = [], seen = {};
  names.forEach(function (k, i) {
    if (!read[i] || seen[gids[i]]) return;
    seen[gids[i]] = true;
    const p = planDonCu_(read[i].values, rg, created[k], cutoff);
    if (p.del.length || p.keepNew.length) plans.push({ tab: k, gid: gids[i], title: read[i].title, values: read[i].values, del: p.del, keepNew: p.keepNew });
  });

  const nCols = plans.reduce(function (n, p) { return n + p.del.length; }, 0);
  const nCells = plans.reduce(function (n, p) { return n + p.del.reduce(function (m, d) { return m + d.filled; }, 0); }, 0);
  const lines = [];
  plans.forEach(function (p) {
    if (p.del.length) {
      lines.push('• ' + p.title + ': xoá ' + p.del.length + ' cột\n   ' + p.del.map(function (d) {
        return normText_(d.header) + (d.parked ? ' (đang tắt)' : '');
      }).join('; '));
    }
    p.keepNew.forEach(function (d) {
      lines.push('• ' + p.title + ': GIỮ "' + normText_(d.header) + '" — script tạo ngày ' +
        Utilities.formatDate(d.created, Session.getScriptTimeZone(), 'dd/MM/yyyy') + ', coi là CTKM mới');
    });
  });
  if (!nCols) { ui.alert('Dọn CTKM cũ ' + label, 'Không có cột nào nằm trọn trong ' + label + '.' + (lines.length ? '\n\n' + lines.join('\n') : ''), ui.ButtonSet.OK); return; }

  const nextM = today.m % 12 + 1;
  const warn = (md_({ d: 31, m: nextM }) >= md_(rg.s) && md_({ d: 1, m: nextM }) <= md_(rg.e))
    ? '\n\n⚠ Khoảng có tháng ' + nextM + ' (tháng tới): cột CTKM tháng ' + nextM + ' mới nhập TAY (không qua script) cũng sẽ bị xoá — kiểm tra kỹ danh sách.' : '';
  const ok = ui.alert('Dọn CTKM cũ ' + label + ' — XEM TRƯỚC',
    'Sẽ xoá ' + nCols + ' cột (' + nCells + ' ô có nội dung). Nội dung được chép sang tab ' + ARCHIVE_SHEET +
    ', mỗi cột ghi vào ' + CFG.LOG_SHEET + '.\n\n' + lines.join('\n') + warn + '\n\nXOÁ các cột trên?', ui.ButtonSet.YES_NO);
  if (ok !== ui.Button.YES) return;

  const byGid = {};
  ss.getSheets().forEach(function (sh) { byGid[sh.getSheetId()] = sh; });
  const lock = LockService.getDocumentLock();
  lock.waitLock(30000);
  const stamp = new Date(), src = 'Dọn CTKM cũ ' + label, done = [];
  try {
    plans.forEach(function (p) {
      if (!p.del.length) return;
      const sh = byGid[p.gid];
      if (!sh) { done.push('✗ ' + p.title + ': không thấy tab'); return; }
      // Tab bị sửa giữa lúc xem trước và lúc xoá → không xoá nhầm cột.
      const nowHeader = sh.getRange(1, 1, 1, sh.getLastColumn()).getDisplayValues()[0];
      const moved = p.del.filter(function (d) { return normText_(nowHeader[d.col]) !== normText_(d.header); });
      if (moved.length) { done.push('✗ ' + p.title + ': tiêu đề cột đã thay đổi từ lúc xem trước, BỎ QUA tab này — chạy lại'); return; }

      const archive = [];
      p.del.forEach(function (d) {
        for (let r = 1; r < p.values.length; r++) {
          const row = p.values[r] || [], v = normText_(row[d.col]);
          if (v) archive.push([stamp, p.tab, p.title, normText_(d.header), normText_(row[1]), normText_(row[2]), v]);
        }
      });
      if (archive.length) appendArchive_(archive);
      columnRuns_(p.del.map(function (d) { return d.col; })).forEach(function (run) { sh.deleteColumns(run.start + 1, run.count); });
      appendLog_(p.del.slice().sort(function (a, b) { return b.col - a.col; }).map(function (d) {
        return [stamp, p.tab, a1_(1, d.col + 1), d.header, '', 'Dọn CTKM cũ: xoá cột (' + d.filled + ' ô, lưu ở ' + ARCHIVE_SHEET + ')', src];
      }));
      done.push('✓ ' + p.title + ': đã xoá ' + p.del.length + ' cột');
    });
  } finally {
    SpreadsheetApp.flush();
    lock.releaseLock();
  }
  ui.alert('Dọn CTKM cũ ' + label, done.join('\n') + '\n\nNội dung các cột đã xoá: tab ' + ARCHIVE_SHEET + '.', ui.ButtonSet.OK);
}

function appendArchive_(rows) {
  const ss = SpreadsheetApp.getActive();
  let sh = ss.getSheetByName(ARCHIVE_SHEET);
  if (!sh) {
    sh = ss.insertSheet(ARCHIVE_SHEET);
    sh.getRange(1, 1, 1, 7).setValues([['Thời gian dọn', 'Tab', 'Tên sheet', 'Tiêu đề cột', 'Mã hàng', 'Tên sản phẩm', 'Nội dung ô']]).setFontWeight('bold');
    sh.setFrozenRows(1);
  }
  const rg = sh.getRange(sh.getLastRow() + 1, 1, rows.length, 7);
  rg.offset(0, 1, rows.length, 6).setNumberFormat('@'); // giữ nguyên chữ ("1+1", "01/02"...)
  rg.setValues(rows);
}

if (typeof module !== 'undefined') module.exports = { planDonCot_, DON_COT_PLAN, planDonCu_, parseCleanRange_, anyHeaderRange_, cutoffDate_, logCreatedAt_, columnRuns_ };
