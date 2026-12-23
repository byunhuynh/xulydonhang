/**
 * NHẬP CTKM VÀO FILE GIÁ (Google Sheet mà app Xử lý đơn hàng đọc).
 *
 * Gắn script này vào ĐÚNG file giá/CTKM (Tiện ích mở rộng → Apps Script),
 * thêm file HTML tên "ChonFile" (nội dung ChonFile.html đi kèm), rồi dùng
 * menu "CTKM" trên thanh menu của sheet:
 *
 *   1. Đọc file CTKM & đối chiếu  → chọn file .xlsx trên máy, tạo tab DOI_CHIEU_CTKM,
 *                                    KHÔNG sửa tab giá. File được đọc ngay trong trình
 *                                    duyệt, không cần đưa lên Drive.
 *   2. Kiểm tra lại sau khi sửa   → sau khi bạn sửa tay mã hàng / nội dung KM /
 *                                    tiêu đề cột trên tab đối chiếu.
 *   3. Ghi các dòng đã tick        → ghi vào tab giá, mỗi ô ghi đều có trong LOG_CTKM.
 *
 * Quy tắc mà app đọc (đã đối chiếu với code Go):
 *   - Tiêu đề cột CTKM phải chứa "dd/mm-dd/mm", GẠCH NỐI, KHÔNG dấu cách
 *     (viết cách nhau = app coi là cột tạm tắt). CTKM qua năm ghi 1 cột, vd "17/12-13/01"
 *     (ngày cuối trước ngày đầu = app hiểu là vắt qua 31/12 — cần bản app từ 22/12/2026).
 *   - Dòng tìm theo cột "Mã hàng"; giá so ở cột D (ĐƠN GIÁ).
 *   - Giảm giá: "Giảm 30%" (app lấy số đứng trước dấu %).
 *   - Tặng hàng: phải có MÃ HÀNG món quà (vd TP30244_02) hoặc dạng "1+1"
 *     (tặng chính sản phẩm đó). "Mua 1 tặng 1" viết chữ thì app KHÔNG hiểu.
 *     Cách đóng gói ghi trong ngoặc nhọn: {KM Bó Kèm - Che Barcode} / {KM Giao Rời - ...}.
 *     Script tự chọn theo chính tab đích (applyPackNotes_): quà thứ 2 trở đi luôn giao rời;
 *     quà đầu theo file → CTKM gần nhất của mã đó → đa số của tab. Ô không ghi {…} thì app
 *     dùng mặc định riêng từng hệ thống (CFG.APP_DEFAULT_NOTE).
 *   - Coop: chữ CM / CF trong tiêu đề cột hoặc trong ô để giới hạn Coopmart/Coopfood.
 */

const CFG = {
  // File SANPHAM (mã hàng ↔ barcode) — app đọc cùng file này.
  PRODUCT_SPREADSHEET_ID: '14nGamUI8fhPiVPNm-Nf_VyHK-8Cx8rvG3KQFFT0spe0',
  PRODUCT_GID: 1944049635,

  // Tab giá trong file này, theo gid (giống settings.bhconfig của app).
  TABS: {
    WINMART: 1817734506, LOTTE: 435921079, SATRA: 2037775257, JMART: 1522007492,
    EMART: 312870626, FUJIMART: 2093700629, BIGC: 925001622, COOP: 1741405320,
    KINGFOOD: 281168437, BHX: 1908343019, MAXIDI: 1722703038, 'MR.DIY': 1923663603,
    'BC MART': 1299713820, OSIFOOD: 931848785, KINGKONG: 43748023, FARMER: 1687376502,
    'JV-MART': 487456827,
    // Gid lấy từ settings.bhconfig của app (mục gid). Gid sai / tab bị tạo lại thì script tự
    // tìm tab theo TÊN (SHEET_ALIASES) — xem resolveTabGids_.
  },

  // Tên sheet trong file CTKM (hoặc dòng "Hệ thống: ...") → tab giá.
  // So khớp trên chữ IN HOA không dấu. Thứ tự có ý nghĩa.
  SHEET_ALIASES: [
    [/OSI\s*FOOD|^OSI/, 'OSIFOOD'],
    [/KING\s*KONG/, 'KINGKONG'],
    [/FARMER|FAMER/, 'FARMER'],
    [/BC\s*MART/, 'BC MART'],
    [/JV/, 'JV-MART'],
    [/^WIN/, 'WINMART'],
    [/LOTTE/, 'LOTTE'],
    [/SATRA/, 'SATRA'],
    [/J\s*MART/, 'JMART'],
    [/E\s*MART/, 'EMART'],
    [/FUJI/, 'FUJIMART'],
    [/^(CRV|GO\b|TOPS)|BIG\s*C/, 'BIGC'],
    [/^(KFM|KING)/, 'KINGFOOD'],
    [/COOP|CNMS/, 'COOP'],
    [/BHX|BACH HOA/, 'BHX'],
    [/MAXIDI/, 'MAXIDI'],
    [/DIY|DYI/, 'MR.DIY'],
  ],

  // Chữ thêm vào đầu tiêu đề cột cho tab COOP, vd 'CM' để chỉ áp Coopmart.
  // Để trống = áp cả Coopmart lẫn Coopfood (như các cột CNMS hiện có).
  COOP_HEADER_PREFIX: '',

  // Ghi chú đóng gói khi tab đích chưa có CTKM tặng quà nào để tham khảo.
  GIFT_NOTE: '{KM Bó Kèm - Che Barcode}',

  // Ô có quà mà KHÔNG ghi {…} thì app tự gán cách đóng gói — mỗi hệ thống một kiểu
  // (đã đối chiếu code Go *_processor.go). Dùng để hiểu đúng các ô cũ khi học cách đóng gói.
  APP_DEFAULT_NOTE: {
    BIGC: '{KM Rời - Không Che Barcode}', EMART: '{KM Rời - Không Che Barcode}',
    LOTTE: '{KM Giao Rời - Không Che Barcode}', WINMART: '{KM Giao Rời - Không Che Barcode}',
    JMART: '{KM Giao Rời - Không Che Barcode}', KINGFOOD: '{KM Giao Rời - Không Che Barcode}',
    FUJIMART: '{KM Bó Kèm - Không Che Barcode}',
    _: '{KM Bó Kèm - Che Barcode}', // Coop, Satra, Maxidi, BHX, MR.DIY, BC Mart...
  },

  REVIEW_SHEET: 'DOI_CHIEU_CTKM',
  LOG_SHEET: 'LOG_CTKM',
  FIRST_CAMPAIGN_COL_MIN: 4, // 0-based: không bao giờ chèn cột trước cột E
};

// ───────────────────────── Cột của tab đối chiếu ─────────────────────────
const REVIEW_COLS = [
  ['apply', 'Ghi?'],
  ['status', 'Trạng thái'],
  ['check', 'Kiểm tra'],
  ['tab', 'Tab đích ✎'],
  ['header', 'Tiêu đề cột ✎'],
  ['code', 'Mã hàng ✎'],
  ['text', 'Nội dung KM ghi vào ô ✎'],
  ['giftCode', 'Mã quà ✎'],
  ['giftCands', 'Gợi ý mã quà (SANPHAM)'],
  ['updPrice', 'Cập nhật giá?'],
  ['barcode', 'Barcode'],
  ['srcName', 'Tên trong file CTKM'],
  ['tabName', 'Tên trong tab / SANPHAM'],
  ['srcPrice', 'Giá mua file (-VAT)'],
  ['tabPrice', 'ĐƠN GIÁ trong tab'],
  ['ck', 'Chiết khấu (file)'],
  ['gift', 'Gift (file)'],
  ['promoPrice', 'Giá mua KM (file)'],
  ['from', 'Áp dụng từ'],
  ['to', 'Áp dụng đến'],
  ['period', 'Kỳ post (file)'],
  ['ontop', 'On top/basket (file)'],
  ['info', 'Ghi chú từ file'],
  ['source', 'Nguồn'],
];
const RC = {}; REVIEW_COLS.forEach((c, i) => { RC[c[0]] = i; });

const LV = { OK: 0, NOTE: 1, REVIEW: 2, ERROR: 3 };
const STATUS_LABEL = ['OK', 'LƯU Ý', 'CẦN XEM', 'LỖI'];
const STATUS_EXISTS = 'ĐÃ CÓ';
const STATUS_DONE = 'ĐÃ GHI';

// ═════════════════════════ Hàm thuần (không gọi dịch vụ Google) ═════════════════════════

function normText_(s) { return String(s == null ? '' : s).replace(/\s+/g, ' ').trim(); }
function fold_(s) {
  return normText_(s).normalize('NFD').replace(/[\u0300-\u036f]/g, '')
    .replace(/đ/g, 'd').replace(/Đ/g, 'D').toUpperCase();
}
function pad2_(n) { return (n < 10 ? '0' : '') + n; }
function escRe_(s) { return s.replace(/[.*+?^${}()|[\]\\]/g, '\\$&'); }

function validYMD_(o) { return o && o.m >= 1 && o.m <= 12 && o.d >= 1 && o.d <= 31 && o.y > 2000 ? o : null; }

/** Ngày → {y,m,d}. Nhận {y,m,d}, Date, 'dd/mm/yyyy', 'yyyy-mm-dd'. */
function toYMD_(v, tz) {
  if (v == null || v === '') return null;
  if (typeof v === 'object' && 'y' in v) return validYMD_(v);
  if (Object.prototype.toString.call(v) === '[object Date]') {
    if (isNaN(v.getTime())) return null;
    if (tz && typeof Utilities !== 'undefined') {
      const p = Utilities.formatDate(v, tz, 'yyyy-MM-dd').split('-');
      return validYMD_({ y: +p[0], m: +p[1], d: +p[2] });
    }
    return validYMD_({ y: v.getFullYear(), m: v.getMonth() + 1, d: v.getDate() });
  }
  const s = String(v).trim();
  let m = s.match(/^(\d{4})-(\d{1,2})-(\d{1,2})/);
  if (m) return validYMD_({ y: +m[1], m: +m[2], d: +m[3] });
  m = s.match(/^(\d{1,2})[\/.\-](\d{1,2})[\/.\-](\d{2,4})$/);
  if (m) { let y = +m[3]; if (y < 100) y += 2000; return validYMD_({ y: y, m: +m[2], d: +m[1] }); }
  return null;
}
function ymdNum_(a) { return a.y * 10000 + a.m * 100 + a.d; }
function ddmm_(a) { return pad2_(a.d) + '/' + pad2_(a.m); }
function ddmmyyyy_(a) { return a ? ddmm_(a) + '/' + a.y : ''; }

/** Giá trong tab ("40.800", "  141.272  ", 145000) → số. */
function parsePrice_(v) {
  if (typeof v === 'number') return v;
  let s = String(v == null ? '' : v).replace(/\s/g, '');
  if (!s) return null;
  if (/,\d{1,2}$/.test(s)) s = s.replace(/\./g, '').replace(',', '.');
  else s = s.replace(/[.,]/g, '');
  const n = parseFloat(s);
  return isNaN(n) ? null : n;
}
function srcNumber_(v) {
  if (typeof v === 'number') return v;
  const s = normText_(v);
  if (!s) return null;
  const n = parseFloat(s.replace(/,/g, ''));
  return isNaN(n) ? null : n;
}

// Đúng regex app dùng (pricing/index.go: dateRangePattern).
const GO_RANGE_RE = /(\d{1,2}\/\d{1,2})-(\d{1,2}\/\d{1,2})/;

/** Đọc khoảng ngày từ tiêu đề cột theo đúng cách app đọc. */
function headerRange_(h) {
  const m = String(h || '').match(GO_RANGE_RE);
  if (!m) return null;
  const a = m[1].split('/'), b = m[2].split('/');
  const s = { d: +a[0], m: +a[1] }, e = { d: +b[0], m: +b[1] };
  if (s.m < 1 || s.m > 12 || e.m < 1 || e.m > 12 || s.d < 1 || s.d > 31 || e.d < 1 || e.d > 31) return null;
  return { s: s, e: e, key: ddmm_(s) + '-' + ddmm_(e), raw: m[0] };
}
/** Khoá so khớp cột: nhãn (không dấu, gọn) + khoảng ngày chuẩn hoá. */
function headerKey_(h) {
  const r = headerRange_(h);
  if (!r) return null;
  const label = fold_(String(h).replace(r.raw, ' ')).replace(/[\s\/\-]+/g, ' ').trim();
  return { label: label, range: r.key, key: label.replace(/\s/g, '') + '|' + r.key };
}

/** Bỏ ngày tháng trong "Kỳ post" để làm nhãn cột: "C624 ( 21/11 - 2/12)" → "C624". */
function cleanLabel_(p) {
  let s = normText_(p);
  s = s.replace(/\([^)]*\d+\s*\/\s*\d+[^)]*\)/g, ' ');
  s = s.replace(/\d{1,2}\s*\/\s*\d{1,2}(\s*\/\s*\d{2,4})?(\s*[-–]\s*\d{1,2}\s*\/\s*\d{1,2}(\s*\/\s*\d{2,4})?)?/g, ' ');
  return normText_(s.replace(/[-–(]\s*$/, '')).replace(/\s*\+\s*/g, '+');
}

function buildHeader_(period, from, to, tab) {
  let label = cleanLabel_(period);
  if (tab === 'COOP' && CFG.COOP_HEADER_PREFIX && fold_(label).indexOf(fold_(CFG.COOP_HEADER_PREFIX)) < 0) {
    label = normText_(CFG.COOP_HEADER_PREFIX + ' ' + label);
  }
  const range = ddmm_(from) + '-' + ddmm_(to);
  return label ? label + '\n' + range : range;
}

/** Tên tab gõ tay / tên sheet → khoá trong CFG.TABS ("Osifood" → OSIFOOD), '' nếu không khớp. */
function canonTab_(name) {
  const f = fold_(name);
  if (!f) return '';
  const keys = Object.keys(CFG.TABS);
  for (let i = 0; i < keys.length; i++) if (fold_(keys[i]).replace(/[\s.\-]/g, '') === f.replace(/[\s.\-]/g, '')) return keys[i];
  return mapTab_(name);
}

function mapTab_(name) {
  const f = fold_(name);
  if (!f) return '';
  for (let i = 0; i < CFG.SHEET_ALIASES.length; i++) {
    if (CFG.SHEET_ALIASES[i][0].test(f)) return CFG.SHEET_ALIASES[i][1];
  }
  return '';
}

/** SANPHAM → tra barcode, tên, và regex nhận mã hàng trong chữ (như FindSkusMentioned). */
function buildProductCtx_(rows) {
  const byBarcode = {}, info = {}, codes = [], products = [];
  rows.forEach(function (r, i) {
    if (i === 0) return;
    const code = normText_(r[0]);
    if (!code) return;
    // Chỉ mã hàng thật (TP30244_02, HH00138...) — bỏ các dòng ghi chú như "km", "LIXI".
    if (!info[code] && /^[A-Z]{1,4}\d{3,}(_\d+)?$/.test(code)) {
      const name = normText_(r[1]);
      info[code] = { name: name };
      codes.push(code);
      if (name && name !== code) {
        const f = expandAbbr_(fold_(name));
        products.push({ code: code, name: name, toks: giftTokens_(f), sizes: sizesOf_(f), pack: packOf_(f) });
      }
    }
    for (let c = 2; c < r.length; c++) {
      const cell = String(r[c] == null ? '' : r[c]).trim().replace(/^'/, '');
      if (/^\d{8,14}$/.test(cell)) {
        const list = byBarcode[cell] || (byBarcode[cell] = []);
        if (list.indexOf(code) < 0) list.push(code);
      }
    }
  });
  codes.sort(function (a, b) { return b.length - a.length; });
  return { byBarcode: byBarcode, info: info, products: products, codeRe: codes.length ? new RegExp(codes.map(escRe_).join('|')) : null };
}

// ───────────── Tự tìm mã quà tặng trong SANPHAM từ mô tả quà ─────────────

const GIFT_ABBR = [
  [/\bNGX\b/g, ' NUOC GIAT XA '], [/\bNG\b/g, ' NUOC GIAT '], [/\bNRC\b/g, ' NUOC RUA CHEN '],
  [/\bNXV\b/g, ' NUOC XA VAI '], [/\bNLS\b/g, ' NUOC LAU SAN '], [/\bNLK\b/g, ' NUOC LAU KINH '],
  [/\bSMILE\s*MON\b|\bSMILEMON\b|\bSMILEMOM\b/g, ' SMILE MOM '],
];
const GIFT_STOP = {};
('HUONG CHIET XUAT DAM DAC QC THUNG MOI MAU TANG MUA TRI GIA K CUNG LOAI BO KEM QUAN GIAO ROI VA ' +
  'TUI CAN CHAI HOP GOI LOGO VER NHAN X V CHE BARCODE KM').split(' ').forEach(function (w) { GIFT_STOP[w] = true; });
const SIZE_RE = /(\d+(?:[.,]\d+)?)\s*(ML|LIT|L|KG|G)\b/g;

function expandAbbr_(f) {
  let s = ' ' + f + ' ';
  GIFT_ABBR.forEach(function (a) { s = s.replace(a[0], a[1]); });
  return normText_(s);
}
function sizesOf_(f) {
  const out = []; let m; SIZE_RE.lastIndex = 0;
  while ((m = SIZE_RE.exec(f))) {
    let n = parseFloat(m[1].replace(',', '.'));
    if (m[2] === 'L' || m[2] === 'LIT' || m[2] === 'KG') n *= 1000;
    out.push(Math.round(n));
  }
  return out;
}
function packOf_(f) { const m = f.match(/\b(TUI|CAN|CHAI|HOP|GOI)\b/); return m ? m[1] : ''; }
function giftTokens_(f) {
  return f.replace(SIZE_RE, ' ').replace(/[^A-Z0-9 ]/g, ' ').split(/\s+/)
    .filter(function (w) { return w && !/^\d+$/.test(w) && !GIFT_STOP[w]; });
}

/**
 * Tìm mã quà trong SANPHAM từ cột Gift của file CTKM, vd "Mua 2 tặng 1 túi bột tẩy lồng
 * Smilemon" → TP30671. "cùng loại" = cùng loại với sản phẩm chính (lấy tên sp chính).
 * Chỉ coi là chắc chắn khi MỌI chữ mô tả quà đều có trong tên, đúng dung tích/quy cách
 * (túi/can/chai) và chỉ có đúng 1 sản phẩm như vậy. Còn lại trả về danh sách gợi ý.
 */
function resolveGift_(gift, mainCode, pctx) {
  let f = fold_(gift);
  const at = f.search(/\bTANG\b/);
  if (at < 0) return null;
  f = f.slice(at + 4).replace(/\{[^}]*\}/g, ' ').replace(/TRI GIA.*$/, ' ').replace(/SAN PHAM/g, ' ');
  f = expandAbbr_(f);
  const sizes = sizesOf_(f), pack = packOf_(f), alt = /\//.test(f);
  let toks = giftTokens_(f);
  const main = pctx.products.find(function (p) { return p.code === mainCode; });
  const mainToks = main ? main.toks : [];
  if (/CUNG LOAI/.test(f) && main) mainToks.forEach(function (t) { if (toks.indexOf(t) < 0) toks.push(t); });
  if (!toks.length) return null;

  const seen = {};
  const cands = pctx.products.filter(function (p) {
    if (p.code === mainCode || seen[p.code]) return false;
    seen[p.code] = true;
    if (sizes.length && !p.sizes.some(function (s) { return sizes.indexOf(s) >= 0; })) return false;
    if (pack && p.pack && p.pack !== pack) return false;
    return true;
  }).map(function (p) {
    return {
      code: p.code, name: p.name,
      score: toks.filter(function (t) { return p.toks.indexOf(t) >= 0; }).length / toks.length,
      tie: mainToks.filter(function (t) { return p.toks.indexOf(t) >= 0; }).length,
    };
  }).filter(function (c) { return c.score >= 0.5; }).sort(function (a, b) {
    return b.score - a.score || b.tie - a.tie || a.name.length - b.name.length;
  }).slice(0, 5);

  const sure = cands.length > 0 && cands[0].score === 1 && !alt && (cands.length === 1 || cands[1].score < 1);
  return { code: sure ? cands[0].code : '', name: sure ? cands[0].name : '', cands: cands };
}

/**
 * Gắn mã quà vào nội dung KM, và đổi "Mua 2 tặng 1" → "Mua 2 + 1" (app đọc số lượng quà
 * theo dạng "N + 1"; chữ nằm giữa như "Mua 2 can tặng 1" bị bỏ vì app cần số đứng sát dấu +).
 * CHỈ đổi khi đã có mã quà: "N + 1" mà không có mã thì app hiểu là tặng chính sản phẩm đó.
 */
function applyGiftCode_(text, code, pctx) {
  let t = String(text);
  if (pctx.codeRe) t = t.replace(new RegExp(pctx.codeRe.source, 'g'), ' ');
  t = t.replace(/mua\s*(\d+)\s*(?:[^\s\d|{]+\s+){0,2}?(?:tặng|tang)\s*1\b\s*/i, 'Mua $1 + 1 ');
  const i = t.indexOf('{');
  t = i >= 0 ? t.slice(0, i).replace(/\s+$/, '') + ' ' + code + ' ' + t.slice(i) : t.replace(/\s+$/, '') + ' ' + code;
  return normText_(t);
}

/** Danh sách gợi ý; mã nào tab đích đã từng dùng làm quà thì đưa lên đầu và đánh dấu. */
function formatCands_(cands, tabCtx) {
  const used = {};
  if (tabCtx) {
    tabCtx.values.forEach(function (row, r) {
      if (r === 0) return;
      for (let c = CFG.FIRST_CAMPAIGN_COL_MIN; c < row.length; c++) {
        const cell = String(row[c] || '');
        (cands || []).forEach(function (k) { if (cell.indexOf(k.code) >= 0) used[k.code] = (used[k.code] || 0) + 1; });
      }
    });
  }
  return (cands || []).slice().sort(function (a, b) { return (used[b.code] ? 1 : 0) - (used[a.code] ? 1 : 0); })
    .map(function (c) { return c.code + ' – ' + c.name + (used[c.code] ? '  ★ tab đã dùng làm quà ' + used[c.code] + ' lần' : ''); }).join('\n');
}

function baseCode_(c) { return String(c).replace(/_\d+$/, ''); }

/** Ô "Mã quà" có thể là mã gõ tay ("TP30343") hoặc mục chọn từ dropdown ("TP30343 – Túi NRC ...") → lấy mã. */
function giftCodeOf_(v) { return normText_(v).split(' ')[0]; }

/** Các mục dropdown của ô "Mã quà" = từng dòng của cột "Gợi ý mã quà". */
function giftOptions_(giftCands) {
  return String(giftCands || '').split('\n').map(normText_).filter(Boolean);
}

/** Một tab giá (getDisplayValues) → chỉ mục dòng/cột. */
function buildTabCtx_(name, values) {
  // Sheets API cắt ô trống cuối dòng → đệm cho mọi dòng cùng độ rộng.
  const width = values.reduce(function (m, r) { return Math.max(m, (r || []).length); }, 0);
  values = values.map(function (r) {
    const row = (r || []).map(function (c) { return c == null ? '' : String(c); });
    while (row.length < width) row.push('');
    return row;
  });
  const header = (values[0] || []).map(function (h) { return String(h == null ? '' : h); });
  let codeCol = header.findIndex(function (h) { return fold_(h).indexOf('MA HANG') >= 0; });
  if (codeCol < 0) codeCol = 1;
  const rowByCode = {}, rowsByBase = {};
  for (let r = 1; r < values.length; r++) {
    const code = normText_(values[r][codeCol]);
    if (!code) continue;
    if (rowByCode[code] == null) rowByCode[code] = r;
    const b = baseCode_(code);
    (rowsByBase[b] = rowsByBase[b] || []).push(code);
  }
  return { name: name, values: values, header: header, codeCol: codeCol, rowByCode: rowByCode, rowsByBase: rowsByBase };
}

/** Vị trí (0-based) chèn cột CTKM mới: trước cột CTKM đầu tiên (giữ cột cố định bên trái). */
function insertPos_(header) {
  for (let i = CFG.FIRST_CAMPAIGN_COL_MIN; i < header.length; i++) {
    if (/\d{1,2}\s*\/\s*\d{1,2}/.test(header[i])) return i;
  }
  return Math.max(CFG.FIRST_CAMPAIGN_COL_MIN, header.length);
}

/**
 * Tìm cột cùng chương trình: cùng khoảng ngày VÀ nhãn trùng nhau (bỏ dấu cách,
 * hoặc nhãn này chứa nhãn kia: "post 2623" = "POST2623", "QUÝ 4" ⊂ "CTKM Quý 4").
 * Nếu không có thì báo cột trùng khoảng ngày mà khác nhãn (nếu có).
 */
function findColumn_(tabCtx, header) {
  const k = headerKey_(header);
  if (!k) return { col: -1, sameRange: '' };
  const a = k.label.replace(/\s/g, '');
  let sameRange = '';
  for (let i = CFG.FIRST_CAMPAIGN_COL_MIN; i < tabCtx.header.length; i++) {
    const hk = headerKey_(tabCtx.header[i]);
    if (!hk || hk.range !== k.range) continue;
    const b = hk.label.replace(/\s/g, '');
    if (a === b || (a && b && (a.indexOf(b) >= 0 || b.indexOf(a) >= 0))) return { col: i, sameRange: '' };
    if (!sameRange) sameRange = normText_(tabCtx.header[i]);
  }
  return { col: -1, sameRange: sameRange };
}

/**
 * Hai nội dung KM có cùng nghĩa với app không: "45%" = "Giảm 45%",
 * "1+1" = "1+1 {KM Bó Kèm - Che Barcode}" ở Coop (không có ngoặc nhọn thì app dùng mặc định
 * của hệ thống — CFG.APP_DEFAULT_NOTE; BigC/Lotte/Emart... mặc định là giao rời).
 * Trong ngoặc nhọn chỉ so có "bó kèm/quấn kèm" hay không — đó là điều app dùng.
 */
function samePromo_(a, b, tab) {
  // Không ghi {…} thì app dùng mặc định của hệ thống (BigC/Lotte/Emart... là giao rời).
  const dflt = isBundleNote_(CFG.APP_DEFAULT_NOTE[tab] || CFG.APP_DEFAULT_NOTE._) ? 'B' : 'L';
  const canon = function (t) {
    const braces = String(t).match(/\{[^}]*\}/g);
    const bundle = braces ? (/BO KEM|QUAN KEM/.test(fold_(braces.join(' '))) ? 'B' : 'L') : dflt;
    const body = fold_(String(t).replace(/\{[^}]*\}/g, ' ')).replace(/\bGIAM\b|\bGIA\b|\bMUA\b/g, ' ').replace(/[^A-Z0-9%+_]/g, '');
    return body + '|' + (/\+|TANG/.test(body) ? bundle : '');
  };
  return canon(a) === canon(b);
}

function lookupCode_(tabCtx, pctx, barcode) {
  const cands = pctx.byBarcode[barcode] || [];
  if (!cands.length) return { code: '', note: 'Barcode không có trong SANPHAM' };
  if (!tabCtx) return { code: cands[0], note: '' };
  for (let i = 0; i < cands.length; i++) if (tabCtx.rowByCode[cands[i]] != null) return { code: cands[i], note: '' };
  for (let i = 0; i < cands.length; i++) {
    const inTab = tabCtx.rowsByBase[baseCode_(cands[i])];
    if (inTab && inTab.length === 1) {
      return { code: inTab[0], note: 'SANPHAM ghi ' + cands[i] + ', tab dùng ' + inTab[0] };
    }
  }
  return { code: cands[0], note: cands.length > 1 ? 'SANPHAM có nhiều mã: ' + cands.join(', ') : '' };
}

function discountText_(ck) {
  if (ck == null || ck === '') return { text: '' };
  if (typeof ck === 'string') {
    const s = normText_(ck);
    if (!s) return { text: '' };
    if (/%/.test(s)) return { text: /gi[aả]m/i.test(s) ? s : 'Giảm ' + s };
    const n = parseFloat(s.replace(',', '.'));
    if (isNaN(n)) return { text: s, warn: 'Chiết khấu không phải số: "' + s + '"' };
    ck = n;
  }
  if (ck === 0) return { text: '' };
  if (ck > 100) return { text: 'Giảm ' + ck, warn: 'Chiết khấu ' + ck + ' > 100 — có thể là số tiền, xem lại' };
  const pct = Math.round((ck < 1 ? ck * 100 : ck) * 100) / 100;
  return { text: 'Giảm ' + pct + '%', warn: ck === 1 ? 'Chiết khấu = 1: hiểu là 1%, xem lại' : '' };
}

/**
 * Nội dung quà từ cột Gift. KHÔNG tự thêm ghi chú đóng gói {…} ở đây — cách đóng gói
 * phụ thuộc tab đích, do applyPackNotes_ quyết định sau. loose = cách đóng gói file ghi rõ
 * ('loose' giao rời / 'bundle' bó-quấn kèm / '' không ghi).
 */
function giftText_(gift, pctx) {
  const g = normText_(gift);
  if (!g) return { text: '' };
  // Cột Gift nhưng không phải tặng hàng (vd "Giảm giá 30%") → giữ nguyên.
  if (!/TANG|QUA|\+\s*1/.test(fold_(g))) return { text: g };
  const plain = fold_(g.replace(/\{[^}]*\}/g, ' '));
  // File ghi rõ cách đóng gói thì theo file: 'loose' (giao rời) / 'bundle' (bó/quấn kèm).
  const loose = /GIAO ROI/.test(plain) ? 'loose' : /BO KEM|QUAN KEM/.test(plain) ? 'bundle' : '';
  if ((pctx.codeRe && pctx.codeRe.test(g)) || /\d+\s*\+\s*1/.test(g)) return { text: g, loose: loose };
  const m = fold_(g).match(/MUA\s*(\d+)\s*(?:TANG|\+)\s*1\b(.*)$/);
  if (m) {
    const rest = m[2].replace(/CUNG LOAI|BO KEM|QUAN KEM|GIAO ROI|SAN PHAM|\bSP\b|[\s.,;:()\-]/g, '');
    if (!rest) {
      const brace = (g.match(/\{[^}]*\}/) || [''])[0];
      return { text: normText_(m[1] + '+1 ' + brace), loose: loose, info: '"' + g + '" → ' + m[1] + '+1 (tặng chính sản phẩm này' + (loose === 'loose' ? ', giao rời — không bó kèm' : loose === 'bundle' ? ', bó kèm' : '') + ')' };
    }
  }
  return { text: g, loose: loose, needCode: true };
}

// ───────────── Cách đóng gói quà {…}: học theo chính tab đích ─────────────

const BRACE_RE = /\{[^}]*\}/;
function isBundleNote_(b) { return /BO KEM|QUAN KEM/.test(fold_(b)); }
function isLooseNote_(b) { return /GIAO\s*ROI|\bROI\b/.test(fold_(b)); }
function isGiftSegment_(seg, pctx) {
  if (BRACE_RE.test(seg) || /TANG|QUA|\d+\s*\+\s*\d/.test(fold_(seg))) return true;
  return pctx ? !!(pctx.codeRe && pctx.codeRe.test(seg)) : /\b[A-Z]{2}\d{4,}(_\d+)?\b/.test(seg);
}

/**
 * Đọc mọi ô CTKM của tab: ghi chú {…} mỗi hệ thống hay dùng (đúng chữ tab đang viết),
 * và ghi chú của quà ĐẦU TIÊN trong CTKM gần nhất của từng mã hàng (cột CTKM mới
 * được chèn bên trái nên đọc từ trái sang = mới nhất trước).
 */
function packNotesOf_(tabCtx) {
  if (!tabCtx) return null;
  if (tabCtx._pack) return tabCtx._pack;
  const appDefault = CFG.APP_DEFAULT_NOTE[tabCtx.name] || CFG.APP_DEFAULT_NOTE._;
  const bundle = {}, loose = {}, byCode = {};
  let nb = 0, nl = 0;
  const top = function (cnt) { return Object.keys(cnt).sort(function (a, b) { return cnt[b] - cnt[a]; })[0] || ''; };
  // Bỏ qua cột do chính script này tạo (LOG_CTKM): ghi chú trong đó là mặc định script tự
  // điền, học lại từ đó thì lỗi cũ cứ lặp mãi.
  const skip = tabCtx.scriptHeaders || {};
  const cols = [];
  for (let c = CFG.FIRST_CAMPAIGN_COL_MIN; c < tabCtx.header.length; c++) {
    if (headerRange_(tabCtx.header[c]) && !skip[normText_(tabCtx.header[c])]) cols.push(c);
  }
  for (let r = 1; r < tabCtx.values.length; r++) {
    const code = normText_(tabCtx.values[r][tabCtx.codeCol]);
    for (let k = 0; k < cols.length; k++) {
      const c = cols[k];
      // Ghi chú của QUÀ ĐẦU TIÊN trong ô. Ô có quà mà không ghi {…} thì app dùng mặc định
      // riêng của hệ thống đó (CFG.APP_DEFAULT_NOTE) — tính đúng như app hiểu.
      let note = '';
      String(tabCtx.values[r][c] || '').split('|').some(function (seg) {
        if (!isGiftSegment_(seg, null)) return false;
        note = normText_((seg.match(BRACE_RE) || [appDefault])[0]);
        return true;
      });
      if (!note) continue;
      if (isBundleNote_(note)) { bundle[note] = (bundle[note] || 0) + 1; nb++; }
      else { loose[note] = (loose[note] || 0) + 1; nl++; }
      if (code && !byCode[code]) byCode[code] = { note: note, header: normText_(tabCtx.header[c]) };
    }
  }
  return (tabCtx._pack = { bundle: top(bundle), loose: top(loose), nBundle: nb, nLoose: nl, byCode: byCode });
}

const DEFAULT_LOOSE_NOTE = '{KM Giao Rời - Che Barcode}';

/**
 * Thêm ghi chú đóng gói cho từng phần quà (tách theo "|") chưa có {…}:
 *   - Quà thứ 2 trở đi → GIAO RỜI (không quấn nhiều quà vào một sản phẩm chính).
 *   - Quà đầu tiên: file ghi "giao rời"/"bó kèm" → theo file; không thì theo CTKM gần nhất của
 *     chính mã này trong tab; không có thì theo đa số của tab (tab chỉ toàn giao rời
 *     thì giao rời); tab chưa có ghi chú nào thì dùng CFG.GIFT_NOTE.
 * Trả về { text, info } — info giải thích ghi chú đã chọn.
 */
function applyPackNotes_(text, tabCtx, mainCode, pctx, filePack) {
  const pack = packNotesOf_(tabCtx) || { bundle: '', loose: '', nBundle: 0, nLoose: 0, byCode: {} };
  const looseNote = pack.loose || DEFAULT_LOOSE_NOTE;
  const info = [];
  let gi = 0;
  const segs = String(text).split('|').map(function (seg) {
    seg = normText_(seg);
    if (!seg || !isGiftSegment_(seg, pctx)) return seg;
    const idx = gi++;
    if (BRACE_RE.test(seg)) return seg;
    let note, why;
    if (idx > 0) { note = looseNote; why = 'quà thứ ' + (idx + 1) + ' → giao rời (không quấn nhiều quà vào hàng chính)'; }
    else if (filePack === 'loose') { note = looseNote; why = 'file ghi giao rời'; }
    else if (filePack === 'bundle') { note = pack.bundle || CFG.GIFT_NOTE; why = 'file ghi bó/quấn kèm'; }
    else if (pack.byCode[mainCode]) { note = pack.byCode[mainCode].note; why = 'theo CTKM gần nhất của ' + mainCode + ' trong tab (cột "' + pack.byCode[mainCode].header + '")'; }
    else if (pack.nBundle + pack.nLoose > 0) {
      const useLoose = pack.nLoose > pack.nBundle;
      note = useLoose ? looseNote : pack.bundle;
      why = 'theo đa số CTKM của tab (' + pack.nBundle + ' bó kèm / ' + pack.nLoose + ' giao rời)';
    } else { note = CFG.GIFT_NOTE; why = 'tab chưa có ghi chú nào — dùng mặc định'; }
    info.push('Đóng gói quà ' + (idx + 1) + ': ' + note + ' — ' + why);
    return seg + ' ' + note;
  });
  return { text: segs.filter(Boolean).join(' | '), info: info };
}

/** Quà thứ 2 trở đi mà vẫn ghi bó kèm → cần xem (không quấn được nhiều quà vào hàng chính). */
function bundledExtraGifts_(text, pctx) {
  let gi = 0, bad = 0;
  String(text).split('|').forEach(function (seg) {
    if (!isGiftSegment_(seg, pctx)) return;
    const b = (seg.match(BRACE_RE) || [''])[0];
    if (gi++ > 0 && b && isBundleNote_(b)) bad++;
  });
  return bad;
}

function needsGiftCode_(text, pctx) {
  const f = fold_(text);
  if (!/TANG|QUA/.test(f)) return false;
  if (/\d+\s*\+\s*1/.test(text)) return false;
  return !(pctx.codeRe && pctx.codeRe.test(text));
}

/** Đọc 1 sheet của file CTKM (ô ngày đã là {y,m,d} hoặc chuỗi). */
function parseSource_(src) {
  const v = src.values;
  const out = { file: src.file, sheet: src.sheet, tab: '', system: '', lines: [], error: '' };
  let hr = -1;
  for (let r = 0; r < Math.min(20, v.length) && hr < 0; r++) {
    if ((v[r] || []).some(function (c) { return fold_(c) === 'BARCODE'; })) hr = r;
  }
  for (let r = 0; r < Math.max(hr, 0); r++) {
    (v[r] || []).forEach(function (c) {
      const f = fold_(c);
      if (f.indexOf('HE THONG') === 0) out.system = normText_(String(c).split(':').slice(1).join(':'));
    });
  }
  out.tab = mapTab_(src.sheet) || mapTab_(out.system);
  if (hr < 0) { out.error = 'Không thấy cột "Barcode"'; return out; }

  function find(pred) {
    for (let r = hr; r <= hr + 2 && r < v.length; r++) {
      const row = v[r] || [];
      for (let c = 0; c < row.length; c++) if (pred(fold_(row[c]))) return c;
    }
    return -1;
  }
  const col = {
    barcode: find(function (l) { return l === 'BARCODE'; }),
    name: find(function (l) { return l.indexOf('DIEN GIAI') === 0 || l.indexOf('TEN SAN PHAM') === 0; }),
    price: find(function (l) { return l.indexOf('GIA MUA') === 0 && l.indexOf('KM') < 0; }),
    ck: find(function (l) { return l.indexOf('CHIET KHAU') === 0; }),
    gift: find(function (l) { return l === 'GIFT' || l.indexOf('QUA TANG') === 0; }),
    promoPrice: find(function (l) { return l.indexOf('GIA MUA KM') === 0; }),
    apply: find(function (l) { return l.indexOf('NGAY AP DUNG') === 0; }),
    timing: find(function (l) { return l.indexOf('TIMING') === 0; }),
    period: find(function (l) { return l.indexOf('KY POST') === 0; }),
    ontop: find(function (l) { return l.indexOf('ON TOP') === 0; }),
  };
  const cell = function (row, c) { return c >= 0 ? row[c] : ''; };
  for (let r = hr + 3; r < v.length; r++) {
    const row = v[r] || [];
    const barcode = String(cell(row, col.barcode) == null ? '' : cell(row, col.barcode)).replace(/\D/g, '');
    if (barcode.length < 8) continue;
    out.lines.push({
      row: r + 1, barcode: barcode,
      name: normText_(cell(row, col.name)),
      price: srcNumber_(cell(row, col.price)),
      ck: cell(row, col.ck), gift: normText_(cell(row, col.gift)),
      promoPrice: srcNumber_(cell(row, col.promoPrice)),
      aFrom: toYMD_(cell(row, col.apply)), aTo: col.apply >= 0 ? toYMD_(row[col.apply + 1]) : null,
      tFrom: toYMD_(cell(row, col.timing)), tTo: col.timing >= 0 ? toYMD_(row[col.timing + 1]) : null,
      period: normText_(cell(row, col.period)),
      ontop: normText_(cell(row, col.ontop)),
    });
  }
  return out;
}

/** Kiểm tra 1 dòng đối chiếu theo các ô hiện tại (kể cả ô người dùng đã sửa). */
function validateRow_(row, ctx, seen, today) {
  const msgs = []; let level = LV.OK; let exists = false;
  const add = function (lv, msg) { msgs.push(msg); if (lv > level) level = lv; };
  row.tab = canonTab_(row.tab) || normText_(row.tab); // gõ "Osifood" / "osifood" = OSIFOOD
  const tab = ctx.tabs[row.tab];

  // Cột "Mã quà": tự tìm hoặc người dùng gõ → gắn vào nội dung KM nếu nội dung chưa có.
  const giftCode = giftCodeOf_(row.giftCode);
  if (giftCode) {
    const gi = ctx.pctx.info[giftCode];
    if (!gi) add(LV.ERROR, 'Mã quà ' + giftCode + ' không có trong SANPHAM');
    else {
      if (String(row.text || '').indexOf(giftCode) < 0) row.text = applyGiftCode_(row.text, giftCode, ctx.pctx);
      add(LV.NOTE, 'Quà: ' + giftCode + ' – ' + gi.name + ' → kiểm tra đúng món quà');
    }
  }
  const code = normText_(row.code), text = String(row.text || '').trim();

  if (!row.tab) add(LV.ERROR, 'Chưa rõ tab đích — chọn ở cột "Tab đích"');
  else if (!CFG.TABS[row.tab]) add(LV.ERROR, 'Không có tab "' + row.tab + '" trong CFG.TABS — chọn một trong: ' + Object.keys(CFG.TABS).join(', '));
  else if (!tab) add(LV.ERROR, 'Không thấy tab ' + row.tab + ' trong file giá (gid ' + CFG.TABS[row.tab] + ', cũng không có tab nào tên khớp) — sửa gid trong CFG.TABS');

  const hr = headerRange_(row.header);
  if (!hr) add(LV.ERROR, 'Tiêu đề cột phải chứa dd/mm-dd/mm (gạch nối, không dấu cách)');
  else if (hr.s.m === hr.e.m && hr.s.d === hr.e.d) add(LV.REVIEW, 'CTKM chỉ có 1 ngày (' + hr.key + ') — kiểm tra lại ngày trong file');
  else {
    let days = Math.round((Date.UTC(2001, hr.e.m - 1, hr.e.d) - Date.UTC(2001, hr.s.m - 1, hr.s.d)) / 86400000) + 1;
    if (days <= 0) days += 365; // "17/12-13/01": vắt qua 31/12
    if (days > 100) add(LV.REVIEW, 'CTKM kéo dài ' + days + ' ngày (' + hr.key + ') — kiểm tra lại năm của ngày trong file (app không xét năm, cột này áp mọi năm)');
  }

  const to = toYMD_(row.to);
  if (to && ymdNum_(to) < ymdNum_(today)) add(LV.REVIEW, 'Đã hết hạn ' + ddmmyyyy_(to));

  if (text && bundledExtraGifts_(text, ctx.pctx)) {
    add(LV.REVIEW, 'Có quà thứ 2 trở đi ghi "bó kèm" — không quấn được nhiều quà vào hàng chính, nên đổi thành giao rời');
  }
  if (!text) add(LV.ERROR, 'Không có nội dung KM (chiết khấu 0, không có gift)');
  else if (needsGiftCode_(text, ctx.pctx)) {
    add(LV.REVIEW, 'Quà tặng chưa có mã hàng → app không tạo được dòng hàng tặng. ' +
      (row.giftCands ? 'Chọn mã quà trong ô dropdown cột "Mã quà" (xem gợi ý bên cạnh) rồi chạy "2. Kiểm tra lại"'
        : 'Gõ mã quà vào cột "Mã quà" (hoặc sửa thành "1+1" nếu tặng chính sản phẩm) rồi chạy "2. Kiểm tra lại"'));
  }

  row.tabName = ''; row.tabPrice = '';
  if (!code) add(LV.ERROR, 'Thiếu mã hàng');
  else if (tab) {
    const r = tab.rowByCode[code];
    if (r == null) {
      if (ctx.pctx.info[code]) {
        row.tabName = ctx.pctx.info[code].name;
        add(LV.REVIEW, 'Tab ' + row.tab + ' chưa có dòng ' + code + ' — tick "Ghi?" sẽ THÊM DÒNG MỚI (kèm giá file)');
      } else add(LV.ERROR, 'Mã ' + code + ' không có trong tab lẫn SANPHAM');
    } else {
      row.tabName = normText_(tab.values[r][2]);
      const tp = parsePrice_(tab.values[r][3]);
      row.tabPrice = tp == null ? '' : tp;
      const sp = srcNumber_(row.srcPrice);
      if (sp != null && tp != null && Math.abs(Math.round(sp) - tp) >= 1) {
        add(LV.NOTE, 'Lệch giá: file ' + Math.round(sp) + ' ≠ tab ' + tp + ' → tick "Cập nhật giá" nếu giá file đúng');
      } else if (sp != null && tp == null) add(LV.NOTE, 'Tab chưa có ĐƠN GIÁ — tick "Cập nhật giá" để ghi ' + Math.round(sp));
      if (hr) {
        const fc = findColumn_(tab, row.header);
        if (fc.col >= 0) {
          const old = normText_(tab.values[r][fc.col]);
          if (old && samePromo_(old, text, row.tab)) { exists = true; msgs.push('Ô đã có: "' + old + '" (cùng nghĩa, không cần ghi)'); }
          else if (old) add(LV.ERROR, 'Ô đã có nội dung khác: "' + old + '" — sửa tay trên tab nếu muốn thay');
          else msgs.push('Ghi vào cột có sẵn');
        } else {
          msgs.push('Sẽ tạo cột mới');
          if (fc.sameRange) add(LV.REVIEW, 'Tab đã có cột cùng khoảng ngày: "' + fc.sameRange + '" — có phải cùng chương trình? Nếu đúng, sửa tiêu đề cho trùng');
        }
      }
    }
  }

  const hk = headerKey_(row.header);
  if (hk && code && row.tab) {
    const key = row.tab + '|' + hk.key + '|' + code;
    if (seen[key] != null) add(LV.ERROR, 'Trùng với dòng ' + seen[key] + ' (cùng tab, cột, mã) — gộp nội dung vào một dòng');
    else seen[key] = row._line;
  }

  let status = STATUS_LABEL[level];
  if (exists && level < LV.ERROR) status = STATUS_EXISTS;
  return { status: status, level: level, check: msgs.map(function (m) { return '• ' + m; }).join('\n') };
}

/**
 * Ngày kết thúc trước ngày bắt đầu = file gõ nhầm năm (vd 17/12/2026 → 13/01/2026,
 * 01/01/2027 → 30/01/2026). Lấy năm gần nhất (năm bắt đầu hoặc năm sau) để kết thúc ≥ bắt đầu.
 * Không sửa thì CTKM bị tách ngược qua năm thành cột "01/01-31/12" (app hiểu là CẢ NĂM).
 */
function fixEndYear_(from, to, info, what) {
  if (!from || !to || ymdNum_(to) >= ymdNum_(from)) return to;
  for (let y = from.y; y <= from.y + 1; y++) {
    const c = { y: y, m: to.m, d: to.d };
    if (ymdNum_(c) >= ymdNum_(from)) {
      info.push('Ngày kết thúc ' + what + ' ' + ddmmyyyy_(to) + ' trước ngày bắt đầu ' + ddmmyyyy_(from) + ' → hiểu là ' + ddmmyyyy_(c));
      return c;
    }
  }
  return to;
}

/** Từ các sheet nguồn → các dòng đối chiếu (đã kiểm tra). */
function buildReviewRows_(sources, ctx, today) {
  const rows = [], problems = [];
  sources.forEach(function (src) {
    const p = parseSource_(src);
    if (p.error) { problems.push(src.file + ' › ' + src.sheet + ': ' + p.error); return; }
    if (!p.lines.length) { problems.push(src.file + ' › ' + src.sheet + ': không có dòng nào có barcode'); return; }
    let leader = null; // dòng đầu khối: "Kỳ post" có ghi ngày, vd "C702 ( 14/1 - 27/1)"
    p.lines.forEach(function (ln) {
      const info = [];
      const aTo = fixEndYear_(ln.aFrom, ln.aTo, info, 'áp dụng KM');
      const tTo = fixEndYear_(ln.tFrom, ln.tTo, info, 'Timing post');
      let from = ln.aFrom, to = aTo;
      if (!from || !to) { from = from || ln.tFrom; to = to || tTo; if (from && to) info.push('Không có ngày áp dụng KM, dùng Timing post'); }
      else if (ln.tFrom && tTo && (ymdNum_(ln.tFrom) !== ymdNum_(from) || ymdNum_(tTo) !== ymdNum_(to))) {
        info.push('Ngày áp dụng KM (' + ddmm_(from) + '-' + ddmm_(to) + ') khác Timing post (' + ddmm_(ln.tFrom) + '-' + ddmm_(tTo) + ') — tiêu đề dùng ngày áp dụng');
      }

      // File CTKM thường chỉ ghi đúng "Kỳ post" ở dòng đầu mỗi khối, các dòng sau là chữ
      // kéo xuống từ khối trước (vd khối C702 mà dòng 2.. vẫn ghi "C701") → mỗi nhãn sinh
      // một cột trùng. Dòng không ghi ngày mà cùng ngày áp dụng + timing với dòng đầu khối
      // thì dùng nhãn của dòng đầu khối.
      let period = ln.period;
      const dkey = [ln.aFrom, aTo, ln.tFrom, tTo].map(function (d) { return d ? ymdNum_(d) : ''; }).join('|');
      if (/\d{1,2}\s*\/\s*\d{1,2}/.test(ln.period)) leader = { period: ln.period, dkey: dkey, row: ln.row };
      else if (leader && leader.dkey === dkey && fold_(cleanLabel_(ln.period)).replace(/\s/g, '') !== fold_(cleanLabel_(leader.period)).replace(/\s/g, '')) {
        info.push('Kỳ post "' + ln.period + '" khác dòng đầu khối (dòng ' + leader.row + ': "' + leader.period + '") mà cùng ngày → dùng nhãn "' + cleanLabel_(leader.period) + '"');
        period = leader.period;
      }
      const d = discountText_(ln.ck), g = giftText_(ln.gift, ctx.pctx);
      if (d.warn) info.push(d.warn);
      if (g.info) info.push(g.info);
      if (ln.ontop) info.push('On top/basket: ' + ln.ontop + ' (không tự ghi — nếu là KM hoá đơn, ghi tay vào dòng "Hóa Đơn")');
      // Gift đã ghi sẵn mức giảm ("Giảm giá 25% + Tặng ...") thì không thêm "Giảm 25%" lần nữa.
      const pct = (d.text.match(/(\d+(?:\.\d+)?)%/) || [])[1];
      const giftHasPct = pct && new RegExp('(^|[^\\d.])' + pct.replace('.', '\\.') + '\\s*%').test(g.text);
      const look = lookupCode_(ctx.tabs[p.tab], ctx.pctx, ln.barcode);
      const packed = applyPackNotes_([giftHasPct ? '' : d.text, g.text].filter(Boolean).join(' | '),
        ctx.tabs[p.tab], look.code, ctx.pctx, g.loose);
      const text = packed.text;
      packed.info.forEach(function (m) { info.push(m); });
      let giftCode = '', giftCands = '';
      if (g.needCode) {
        const gr = resolveGift_(ln.gift, look.code, ctx.pctx);
        if (gr && gr.code) {
          giftCode = gr.code;
          info.push('Tự tìm mã quà trong SANPHAM: "' + ln.gift + '" → ' + gr.code + ' – ' + gr.name);
        }
        if (gr && gr.cands.length) giftCands = formatCands_(gr.cands, ctx.tabs[p.tab]);
        // Mã tự tìm được → ghi đúng mục tương ứng trong dropdown (để ô không bị đánh dấu "không hợp lệ").
        if (giftCode) giftCode = giftOptions_(giftCands).find(function (o) { return giftCodeOf_(o) === giftCode; }) || giftCode;
      }

      // CTKM qua năm (17/12/2026 → 13/01/2027) ghi 1 cột "17/12-13/01": app hiểu ngày cuối
      // trước ngày đầu là vắt qua 31/12. Không tách 2 cột nữa.
      const segs = [{ from: from && to ? from : null, to: from && to ? to : null }];
      if (from && to && from.y !== to.y) info.push('CTKM qua năm → 1 cột ' + ddmm_(from) + '-' + ddmm_(to) + ' (app hiểu là vắt qua 31/12)');
      segs.forEach(function (sg) {
        const segInfo = info.slice();
        if (look.note) segInfo.push(look.note);
        if (!sg.from) segInfo.push('Thiếu ngày áp dụng / timing — nhập tiêu đề tay');
        rows.push({
          apply: false, status: '', check: '', tab: p.tab,
          header: sg.from ? buildHeader_(period, sg.from, sg.to, p.tab) : cleanLabel_(period),
          code: look.code, text: text, giftCode: giftCode, giftCands: giftCands, updPrice: false, barcode: ln.barcode, srcName: ln.name,
          tabName: '', srcPrice: ln.price == null ? '' : ln.price, tabPrice: '',
          ck: ln.ck == null ? '' : ln.ck, gift: ln.gift, promoPrice: ln.promoPrice == null ? '' : ln.promoPrice,
          from: ddmmyyyy_(sg.from), to: ddmmyyyy_(sg.to), period: ln.period, ontop: ln.ontop,
          info: segInfo.map(function (m) { return '• ' + m; }).join('\n'),
          source: src.file + ' › ' + src.sheet + ' › dòng ' + ln.row,
        });
      });
    });
  });
  // Cùng tab, cùng khoảng ngày, nhãn gần giống ("KFM" / "CTKM KFM") → dùng chung một
  // tiêu đề (cái xuất hiện nhiều nhất), để không tạo 2 cột cho cùng một chương trình.
  const groups = {};
  rows.forEach(function (r) {
    const k = headerKey_(r.header);
    if (!k) return;
    const lab = k.label.replace(/\s/g, '');
    const list = groups[r.tab + '|' + k.range] || (groups[r.tab + '|' + k.range] = []);
    let g = list.find(function (x) { return x.labs.some(function (l) { return l === lab || (l && lab && (l.indexOf(lab) >= 0 || lab.indexOf(l) >= 0)); }); });
    if (!g) { g = { labs: [], count: {}, rows: [] }; list.push(g); }
    if (g.labs.indexOf(lab) < 0) g.labs.push(lab);
    g.count[r.header] = (g.count[r.header] || 0) + 1;
    g.rows.push(r);
  });
  Object.keys(groups).forEach(function (k) {
    groups[k].forEach(function (g) {
      const names = Object.keys(g.count);
      if (names.length < 2) return;
      const best = names.sort(function (a, b) { return g.count[b] - g.count[a]; })[0];
      g.rows.forEach(function (r) {
        if (r.header !== best) {
          r.info = (r.info ? r.info + '\n' : '') + '• Tiêu đề "' + r.header.replace('\n', ' ') + '" gộp với "' + best.replace('\n', ' ') + '" (cùng chương trình)';
          r.header = best;
        }
      });
    });
  });

  // Gom theo tab rồi theo tiêu đề cột cho dễ duyệt.
  const tabOrder = Object.keys(CFG.TABS);
  rows.sort(function (a, b) {
    const ta = tabOrder.indexOf(a.tab), tb = tabOrder.indexOf(b.tab);
    if (ta !== tb) return (ta < 0 ? 999 : ta) - (tb < 0 ? 999 : tb);
    return a.header < b.header ? -1 : a.header > b.header ? 1 : 0;
  });
  const seen = {};
  rows.forEach(function (r, i) {
    r._line = i + 2;
    const v = validateRow_(r, ctx, seen, today);
    r.status = v.status; r.check = v.check;
    r.apply = v.level <= LV.NOTE && v.status !== STATUS_EXISTS;
  });
  return { rows: rows, problems: problems };
}

// ═════════════════════════ Phần chạy trong Google Sheets ═════════════════════════

function onOpen() {
  SpreadsheetApp.getUi().createMenu('CTKM')
    .addItem('1. Đọc file CTKM & đối chiếu', 'menuReadCTKM')
    .addItem('2. Kiểm tra lại sau khi sửa', 'menuRecheck')
    .addItem('3. Ghi các dòng đã tick vào tab giá', 'menuWrite')
    .addSeparator()
    .addItem('Dọn cột trùng: XEM TRƯỚC', 'menuDonCotXemTruoc')
    .addItem('Dọn cột trùng: THỰC HIỆN', 'menuDonCotThucHien')
    .addItem('Dọn CTKM cũ theo thời gian...', 'menuDonCTKMCu')
    .addSeparator()
    .addItem('Hướng dẫn', 'menuHelp')
    .addToUi();
}

function todayYMD_() {
  const p = Utilities.formatDate(new Date(), Session.getScriptTimeZone(), 'yyyy-MM-dd').split('-');
  return { y: +p[0], m: +p[1], d: +p[2] };
}

/**
 * Đọc các tab giá cần dùng + SANPHAM.
 *
 * File giá nặng nên đọc từng tab bằng SpreadsheetApp (getDataRange().getDisplayValues())
 * dễ bị "Dịch vụ Bảng tính đã hết thời gian chờ". Vì vậy:
 *   - chỉ đọc các tab thật sự cần (tab mà file CTKM / tab đối chiếu nhắc tới);
 *   - đọc tất cả trong MỘT lần gọi Sheets API (Values.batchGet), giá trị đã định dạng
 *     giống hệt getDisplayValues; nếu chưa bật dịch vụ Sheets thì quay về cách cũ;
 *   - lỗi hết thời gian chờ thì tự thử lại vài lần.
 */
function loadCtx_(neededTabs) {
  const ss = SpreadsheetApp.getActive();
  const names = (neededTabs && neededTabs.length ? neededTabs : Object.keys(CFG.TABS))
    .filter(function (k, i, a) { return CFG.TABS[k] && a.indexOf(k) === i; });
  const tabs = {}, missing = [];
  const read = readTabsByGid_(ss, resolveTabGids_(ss, names));
  names.forEach(function (k, i) {
    if (!read[i]) { missing.push(k); return; }
    tabs[k] = buildTabCtx_(k, read[i].values);
    tabs[k].title = read[i].title;
  });
  const scriptHeaders = scriptHeadersFromLog_(ss);
  Object.keys(tabs).forEach(function (k) { tabs[k].scriptHeaders = scriptHeaders[k] || {}; });
  const pss = withRetry_(function () { return SpreadsheetApp.openById(CFG.PRODUCT_SPREADSHEET_ID); });
  const prod = readTabsByGid_(pss, [CFG.PRODUCT_GID])[0];
  if (!prod) throw new Error('Không thấy tab SANPHAM (gid ' + CFG.PRODUCT_GID + ') trong file sản phẩm');
  return { tabs: tabs, missing: missing, pctx: buildProductCtx_(prod.values) };
}

/**
 * Gid của từng tab đích. Gid trong CFG.TABS không còn trong file (tab bị xoá tạo lại...) →
 * tìm tab có TÊN khớp (SHEET_ALIASES, hoặc trùng tên khoá), vd tab "Osifood" cho OSIFOOD.
 */
function resolveTabGids_(ss, names) {
  const sheets = withRetry_(function () { return ss.getSheets(); });
  const byGid = {};
  sheets.forEach(function (sh) { byGid[sh.getSheetId()] = sh; });
  return names.map(function (k) {
    if (byGid[CFG.TABS[k]]) return CFG.TABS[k];
    const hit = sheets.find(function (sh) {
      const n = sh.getName();
      return n !== CFG.REVIEW_SHEET && n !== CFG.LOG_SHEET && (canonTab_(n) === k);
    });
    return hit ? hit.getSheetId() : CFG.TABS[k];
  });
}

/** LOG_CTKM → { TAB: { 'tiêu đề cột': true } } các cột do script tạo / đổi tên. */
function scriptHeadersFromLog_(ss) {
  const sh = ss.getSheetByName(CFG.LOG_SHEET);
  if (!sh || sh.getLastRow() < 2) return {};
  return headersFromLogRows_(withRetry_(function () { return sh.getRange(2, 1, sh.getLastRow() - 1, 7).getValues(); }));
}
function headersFromLogRows_(rows) {
  const out = {};
  rows.forEach(function (r) {
    const action = String(r[5] || '');
    if (action === 'Tạo cột' || action.indexOf('Dọn cột: đổi tiêu đề') === 0) {
      const tab = String(r[1] || ''), h = normText_(r[4]);
      if (tab && h) (out[tab] = out[tab] || {})[h] = true;
    }
  });
  return out;
}

/** [gid] → [{title, values} | null], cùng thứ tự. */
function readTabsByGid_(ss, gids) {
  const byGid = {};
  withRetry_(function () { return ss.getSheets(); }).forEach(function (sh) { byGid[sh.getSheetId()] = sh.getName(); });
  const titles = gids.map(function (g) { return byGid[Number(g)] || null; });
  const want = titles.filter(Boolean);
  let valuesByTitle = {};
  if (want.length && typeof Sheets !== 'undefined') {
    const res = withRetry_(function () {
      return Sheets.Spreadsheets.Values.batchGet(ss.getId(), {
        ranges: want.map(function (t) { return "'" + t.replace(/'/g, "''") + "'"; }),
        valueRenderOption: 'FORMATTED_VALUE',
      });
    });
    (res.valueRanges || []).forEach(function (vr, i) { valuesByTitle[want[i]] = vr.values || []; });
  } else {
    want.forEach(function (t) {
      valuesByTitle[t] = withRetry_(function () { return ss.getSheetByName(t).getDataRange().getDisplayValues(); });
    });
  }
  return titles.map(function (t) { return t ? { title: t, values: valuesByTitle[t] || [] } : null; });
}

/** Thử lại khi Google báo hết thời gian chờ / lỗi tạm thời. */
function withRetry_(fn) {
  for (let i = 0; ; i++) {
    try { return fn(); } catch (e) {
      const msg = String(e && e.message || e);
      if (i >= 3 || !/timed out|hết thời gian|thời gian chờ|Service error|Lỗi dịch vụ|backend error|internal error/i.test(msg)) throw e;
      Utilities.sleep(1500 * (i + 1));
    }
  }
}

/** Tab đích cần đọc cho một lần nhập: suy từ tên sheet / dòng "Hệ thống" của file CTKM. */
function tabsForSources_(sources) {
  const out = [];
  sources.forEach(function (s) { const t = parseSource_(s).tab; if (t && out.indexOf(t) < 0) out.push(t); });
  return out;
}

function tabsForRows_(rows) {
  const out = [];
  rows.forEach(function (r) { if (r.tab && out.indexOf(r.tab) < 0) out.push(r.tab); });
  return out;
}

/** Menu 1: mở hộp thoại chọn file .xlsx trên máy tính (đọc ngay trong trình duyệt). */
function menuReadCTKM() {
  const html = HtmlService.createHtmlOutputFromFile('ChonFile').setWidth(560).setHeight(460);
  SpreadsheetApp.getUi().showModalDialog(html, 'Đọc file CTKM từ máy tính');
}

/**
 * Hộp thoại ChonFile.html gọi hàm này với nội dung các file đã đọc:
 * [{name, sheets:[{name, hidden, values}]}] — ô ngày đã là {y,m,d}.
 * Trả về đoạn tóm tắt để hộp thoại hiển thị.
 */
function importCTKMUpload(files) {
  const sources = [], skipped = [];
  (files || []).forEach(function (f) {
    if (f.error) { skipped.push(f.name + ': ' + f.error); return; }
    (f.sheets || []).forEach(function (s) {
      if (s.hidden) { skipped.push(f.name + ' › ' + s.name + ': sheet ẩn'); return; }
      sources.push({ file: f.name, sheet: normText_(s.name), values: s.values || [] });
    });
  });
  if (!sources.length) throw new Error('Không đọc được sheet nào trong các file đã chọn.');

  const ctx = loadCtx_(tabsForSources_(sources));
  const res = buildReviewRows_(sources, ctx, todayYMD_());
  writeReview_(res.rows);
  SpreadsheetApp.getActive().setActiveSheet(reviewSheet_(false));

  const sum = {};
  res.rows.forEach(function (r) { const k = (r.tab || '?') + ' — ' + r.status; sum[k] = (sum[k] || 0) + 1; });
  const notes = res.problems.concat(skipped);
  return 'Đã đọc ' + files.length + ' file, ' + res.rows.length + ' dòng CTKM.\n\n' +
    Object.keys(sum).sort().map(function (k) { return k + ': ' + sum[k]; }).join('\n') +
    (notes.length ? '\n\nBỏ qua:\n' + notes.join('\n') : '') +
    (ctx.missing.length ? '\n\nKhông thấy tab (sai gid?): ' + ctx.missing.join(', ') : '') +
    '\n\nXem tab ' + CFG.REVIEW_SHEET + ': sửa các ô nền vàng nếu cần, chạy "2. Kiểm tra lại", rồi "3. Ghi".';
}

function reviewSheet_(create) {
  const ss = SpreadsheetApp.getActive();
  let sh = ss.getSheetByName(CFG.REVIEW_SHEET);
  if (!sh && create) sh = ss.insertSheet(CFG.REVIEW_SHEET);
  return sh;
}

function rowToArray_(r) { return REVIEW_COLS.map(function (c) { return r[c[0]] == null ? '' : r[c[0]]; }); }

function writeReview_(rows) {
  const sh = reviewSheet_(true);
  sh.clear(); sh.clearConditionalFormatRules();
  sh.getDataRange().clearDataValidations();
  const n = REVIEW_COLS.length;
  const head = sh.getRange(1, 1, 1, n);
  head.setValues([REVIEW_COLS.map(function (c) { return c[1]; })])
    .setFontWeight('bold').setBackground('#1f4e79').setFontColor('#ffffff').setWrap(true).setVerticalAlignment('middle');
  sh.setFrozenRows(1);
  sh.setFrozenColumns(3);
  if (!rows.length) return;

  const body = sh.getRange(2, 1, rows.length, n);
  ['tab', 'header', 'code', 'text', 'giftCode', 'barcode', 'from', 'to', 'period'].forEach(function (k) {
    sh.getRange(2, RC[k] + 1, rows.length, 1).setNumberFormat('@');
  });
  body.setValues(rows.map(rowToArray_)).setVerticalAlignment('top');
  sh.getRange(2, RC.apply + 1, rows.length, 1).insertCheckboxes();
  sh.getRange(2, RC.updPrice + 1, rows.length, 1).insertCheckboxes();
  // Ô "Mã quà": dropdown các mã gợi ý từ SANPHAM; vẫn cho gõ mã khác (allowInvalid).
  sh.getRange(2, RC.giftCode + 1, rows.length, 1).setDataValidations(rows.map(function (r) {
    const opts = giftOptions_(r.giftCands);
    return [opts.length ? SpreadsheetApp.newDataValidation().requireValueInList(opts, true).setAllowInvalid(true)
      .setHelpText('Chọn mã quà trong danh sách hoặc gõ mã khác, rồi chạy "2. Kiểm tra lại"').build() : null];
  }));
  sh.getRange(2, RC.tab + 1, rows.length, 1).setDataValidation(
    SpreadsheetApp.newDataValidation().requireValueInList(Object.keys(CFG.TABS), true).setAllowInvalid(false).build());
  ['srcPrice', 'tabPrice', 'promoPrice'].forEach(function (k) { sh.getRange(2, RC[k] + 1, rows.length, 1).setNumberFormat('#,##0.##'); });
  ['check', 'header', 'text', 'giftCands', 'info', 'srcName', 'tabName'].forEach(function (k) { sh.getRange(2, RC[k] + 1, rows.length, 1).setWrap(true); });
  ['tab', 'header', 'code', 'text', 'giftCode'].forEach(function (k) { sh.getRange(1, RC[k] + 1, rows.length + 1, 1).setBackground('#fff8e1'); });
  head.setBackground('#1f4e79');

  const widths = { apply: 45, status: 80, check: 320, tab: 90, header: 150, code: 100, text: 260, giftCode: 220, giftCands: 280, updPrice: 70, barcode: 115, srcName: 220, tabName: 220, info: 300, source: 260 };
  Object.keys(widths).forEach(function (k) { sh.setColumnWidth(RC[k] + 1, widths[k]); });

  const stCol = sh.getRange(2, RC.status + 1, rows.length, 1);
  const colors = [['LỖI', '#f4c7c3'], ['CẦN XEM', '#fce8b2'], ['LƯU Ý', '#e3f2fd'], ['OK', '#d9ead3'], [STATUS_EXISTS, '#eeeeee'], [STATUS_DONE, '#b7e1cd']];
  sh.setConditionalFormatRules(colors.map(function (c) {
    return SpreadsheetApp.newConditionalFormatRule().whenTextEqualTo(c[0]).setBackground(c[1]).setRanges([stCol]).build();
  }));
}

function readReview_() {
  const sh = reviewSheet_(false);
  if (!sh || sh.getLastRow() < 2) return { sh: sh, rows: [] };
  const vals = sh.getRange(2, 1, sh.getLastRow() - 1, REVIEW_COLS.length).getValues();
  return {
    sh: sh,
    rows: vals.map(function (v, i) {
      const r = { _line: i + 2 };
      REVIEW_COLS.forEach(function (c, j) { r[c[0]] = v[j]; });
      r.apply = r.apply === true; r.updPrice = r.updPrice === true;
      r.tab = canonTab_(r.tab) || normText_(r.tab); r.code = normText_(r.code);
      return r;
    }),
  };
}

function recheckRows_(rows, ctx) {
  const seen = {}, today = todayYMD_();
  rows.forEach(function (r) {
    if (r.status === STATUS_DONE) return;
    const v = validateRow_(r, ctx, seen, today);
    r.status = v.status; r.check = v.check;
    if (v.level === LV.ERROR || v.status === STATUS_EXISTS) r.apply = false;
  });
}

function saveReviewCols_(sh, rows, keys) {
  keys.forEach(function (k) {
    sh.getRange(2, RC[k] + 1, rows.length, 1).setValues(rows.map(function (r) { return [r[k] == null ? '' : r[k]]; }));
  });
}

function menuRecheck() {
  const rv = readReview_();
  if (!rv.rows.length) { SpreadsheetApp.getUi().alert('Chưa có dữ liệu — chạy "1. Đọc file CTKM" trước.'); return; }
  recheckRows_(rv.rows, loadCtx_(tabsForRows_(rv.rows)));
  saveReviewCols_(rv.sh, rv.rows, ['apply', 'status', 'check', 'text', 'giftCode', 'tabName', 'tabPrice']);
  SpreadsheetApp.getActive().toast('Đã kiểm tra lại ' + rv.rows.length + ' dòng.', 'CTKM', 5);
}

function menuWrite() {
  const ui = SpreadsheetApp.getUi();
  const rv = readReview_();
  if (!rv.rows.length) { ui.alert('Chưa có dữ liệu — chạy "1. Đọc file CTKM" trước.'); return; }
  const ctx = loadCtx_(tabsForRows_(rv.rows));
  recheckRows_(rv.rows, ctx);
  const todo = rv.rows.filter(function (r) { return r.apply && r.status !== STATUS_DONE; });
  saveReviewCols_(rv.sh, rv.rows, ['apply', 'status', 'check', 'text', 'giftCode', 'tabName', 'tabPrice']);
  if (!todo.length) { ui.alert('Không có dòng nào được tick (hoặc các dòng tick đều bị LỖI sau khi kiểm tra lại).'); return; }

  const byTab = {};
  todo.forEach(function (r) { (byTab[r.tab] = byTab[r.tab] || []).push(r); });
  const ok = ui.alert('Ghi CTKM', 'Sẽ ghi ' + todo.length + ' ô vào: ' +
    Object.keys(byTab).map(function (t) { return t + ' (' + byTab[t].length + ')'; }).join(', ') +
    '\n\nMỗi thay đổi được lưu vào tab ' + CFG.LOG_SHEET + '. Tiếp tục?', ui.ButtonSet.YES_NO);
  if (ok !== ui.Button.YES) return;

  const lock = LockService.getDocumentLock();
  lock.waitLock(30000);
  const log = [], stamp = new Date();
  let written = 0;
  try {
    Object.keys(byTab).forEach(function (tabName) {
      const tab = ctx.tabs[tabName];
      const sh = withRetry_(function () { return SpreadsheetApp.getActive().getSheetByName(tab.title); });
      byTab[tabName].forEach(function (r) {
        // 1. Cột
        let col = findColumn_(tab, r.header).col;
        if (col < 0) {
          col = insertPos_(tab.header);
          const lastCol = sh.getLastColumn();
          if (col < lastCol) {
            sh.insertColumnBefore(col + 1);
            const nRows = Math.max(tab.values.length + 5, 2);
            sh.getRange(1, col + 2, nRows, 1).copyTo(sh.getRange(1, col + 1, nRows, 1), SpreadsheetApp.CopyPasteType.PASTE_FORMAT, false);
          } else {
            sh.insertColumnAfter(lastCol);
            col = lastCol;
          }
          sh.getRange(1, col + 1).setValue(r.header);
          tab.header.splice(col, 0, String(r.header));
          tab.values.forEach(function (row, i) { row.splice(col, 0, i === 0 ? String(r.header) : ''); });
          log.push([stamp, tabName, a1_(1, col + 1), '', r.header, 'Tạo cột', r.source]);
        }
        // 2. Dòng
        let rowIdx = tab.rowByCode[r.code];
        if (rowIdx == null) {
          rowIdx = tab.values.length;
          const stt = tab.values.reduce(function (m, row, i) { const n = i ? parseInt(row[0], 10) : NaN; return isNaN(n) ? m : Math.max(m, n); }, 0) + 1;
          const price = srcNumber_(r.srcPrice);
          const width = tab.header.length;
          const newRow = new Array(width).fill('');
          newRow[0] = stt; newRow[tab.codeCol] = r.code; newRow[2] = r.tabName || r.srcName; newRow[3] = price == null ? '' : Math.round(price);
          sh.getRange(rowIdx + 1, 1, 1, 4).setValues([[newRow[0], newRow[1], newRow[2], newRow[3]]]);
          copyPriceFormat_(sh, rowIdx + 1);
          tab.values.push(newRow.map(String));
          tab.rowByCode[r.code] = rowIdx;
          log.push([stamp, tabName, a1_(rowIdx + 1, 1), '', r.code + ' | ' + newRow[2] + ' | ' + newRow[3], 'Thêm dòng', r.source]);
        }
        // 3. Ô KM
        const old = normText_(tab.values[rowIdx][col]);
        if (old) {
          const same = samePromo_(old, r.text, tabName);
          r.status = same ? STATUS_EXISTS : 'LỖI'; r.apply = false;
          r.check = '• Ô ' + a1_(rowIdx + 1, col + 1) + ' đã có "' + old + '"' + (same ? ' (cùng nghĩa)' : ' — không ghi đè');
          return;
        }
        sh.getRange(rowIdx + 1, col + 1).setNumberFormat('@').setValue(r.text);
        tab.values[rowIdx][col] = String(r.text);
        log.push([stamp, tabName, a1_(rowIdx + 1, col + 1), old, r.text, 'Ghi KM', r.source]);
        // 4. Giá
        if (r.updPrice) {
          const p = srcNumber_(r.srcPrice);
          if (p != null) {
            const oldP = tab.values[rowIdx][3];
            sh.getRange(rowIdx + 1, 4).setValue(Math.round(p));
            copyPriceFormat_(sh, rowIdx + 1);
            tab.values[rowIdx][3] = String(Math.round(p));
            log.push([stamp, tabName, a1_(rowIdx + 1, 4), oldP, Math.round(p), 'Cập nhật giá', r.source]);
          }
        }
        written++;
        r.status = STATUS_DONE; r.apply = false;
        r.check = '• Đã ghi ' + sh.getName() + '!' + a1_(rowIdx + 1, col + 1) + ' lúc ' + Utilities.formatDate(stamp, Session.getScriptTimeZone(), 'dd/MM HH:mm');
      });
    });
  } finally {
    if (log.length) appendLog_(log);
    saveReviewCols_(rv.sh, rv.rows, ['apply', 'status', 'check']);
    SpreadsheetApp.flush();
    lock.releaseLock();
  }
  ui.alert('Đã ghi ' + written + '/' + todo.length + ' dòng. Chi tiết từng ô trong tab ' + CFG.LOG_SHEET + '.');
}

function copyPriceFormat_(sh, row) {
  const fmtRow = row > 3 ? 3 : row + 1; // dòng dữ liệu đầu tiên của tab
  if (fmtRow !== row) sh.getRange(row, 4).setNumberFormat(sh.getRange(fmtRow, 4).getNumberFormat());
}

function a1_(row, col) {
  let s = '';
  while (col > 0) { const m = (col - 1) % 26; s = String.fromCharCode(65 + m) + s; col = Math.floor((col - 1) / 26); }
  return s + row;
}

function appendLog_(rows) {
  const ss = SpreadsheetApp.getActive();
  let sh = ss.getSheetByName(CFG.LOG_SHEET);
  if (!sh) {
    sh = ss.insertSheet(CFG.LOG_SHEET);
    sh.getRange(1, 1, 1, 7).setValues([['Thời gian', 'Tab', 'Ô', 'Giá trị cũ', 'Giá trị mới', 'Thao tác', 'Nguồn']]).setFontWeight('bold');
    sh.setFrozenRows(1);
  }
  sh.getRange(sh.getLastRow() + 1, 1, rows.length, 7).setValues(rows);
}

function menuHelp() {
  SpreadsheetApp.getUi().alert('Nhập CTKM',
    '1. CTKM → "1. Đọc file CTKM & đối chiếu".\n' +
    '2. Chọn các file CTKM (.xlsx) trên máy tính (giữ Ctrl để chọn nhiều file).\n' +
    '3. Trên tab ' + CFG.REVIEW_SHEET + ', xem cột Trạng thái:\n' +
    '   OK / LƯU Ý: đã tick sẵn.  CẦN XEM: tự quyết rồi tick.  LỖI: phải sửa.\n' +
    '   ĐÃ CÓ: tab đã có đúng nội dung, bỏ qua.\n' +
    '   Sửa được: Tab đích, Tiêu đề cột, Mã hàng, Nội dung KM (cột nền vàng).\n' +
    '4. Sửa xong → "2. Kiểm tra lại".\n' +
    '5. "3. Ghi các dòng đã tick" — không bao giờ ghi đè ô đã có nội dung khác.\n\n' +
    'Quy tắc app: tiêu đề có dd/mm-dd/mm (gạch nối, không cách); quà tặng phải có mã hàng hoặc "1+1".',
    SpreadsheetApp.getUi().ButtonSet.OK);
}

// Cho phép chạy thử bằng Node (không ảnh hưởng Apps Script).
if (typeof module !== 'undefined') {
  module.exports = { headersFromLogRows_, applyPackNotes_, packNotesOf_, buildReviewRows_, buildProductCtx_, buildTabCtx_, parseSource_, validateRow_, headerRange_, headerKey_, cleanLabel_, giftText_, discountText_, insertPos_, findColumn_, CFG };
}
