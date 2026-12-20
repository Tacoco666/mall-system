/**
 * 拾物 SHIWU — 前端应用
 *
 * 纯原生 JS，零依赖，零构建。
 * 路由用 hash，数据用 localStorage 持久化。
 *
 * 后端接口就绪后，把 API_BASE 指向服务地址即可；
 * 未就绪时页面自动使用 data.js 里的 mock 数据，不影响演示。
 */
(function () {
  'use strict';

  /* ============ 工具 ============ */
  const $ = (sel, root) => (root || document).querySelector(sel);
  const $$ = (sel, root) => Array.from((root || document).querySelectorAll(sel));
  const app = $('#app');

  const icon = (name, cls) =>
    '<svg' + (cls ? ' class="' + cls + '"' : '') + '><use href="#' + name + '"></use></svg>';

  const esc = (s) => String(s == null ? '' : s).replace(/[&<>"']/g, (m) => (
    { '&': '&amp;', '<': '&lt;', '>': '&gt;', '"': '&quot;', "'": '&#39;' }[m]
  ));

  const yuan = (cents) => '¥' + (cents / 100).toFixed(2).replace(/\.00$/, '');

  /* ============ 目录（分类 + 商品，数据来自后端） ============
   * 后端 GET /categories 只有 id/name/sort，没有 slug、图标、配色，
   * 这些纯展示属性在前端补一层。按分类 id 映射，id 变了要同步改这里。 */
  const CAT_META = {
    1: { slug: 'digital', icon: 'i-headphones', tone: 'digital',    desc: '手机、耳机与随身数码' },
    2: { slug: 'home',    icon: 'i-kettle',     tone: 'home',       desc: '让日常更顺手的电器' },
    3: { slug: 'apparel', icon: 'i-box',        tone: 'home',       desc: '穿在身上的日常' },
    4: { slug: 'books',   icon: 'i-notebook',   tone: 'stationery', desc: '书、本与文娱小物' },
    5: { slug: 'food',    icon: 'i-beans',      tone: 'coffee',     desc: '吃的喝的，新鲜到家' }
  };
  const CAT_FALLBACK = { slug: 'other', icon: 'i-box', tone: 'digital', desc: '其他好物' };

  const catalog = {
    live: false,       // true = 商品/分类来自后端；false = 退回 data.js 的演示数据
    loaded: false,
    total: 0,          // 在售商品总数（后端返回的 total）
    categories: [],    // 归一化后的分类
    products: [],      // 已加载的商品，购物车 / 关联推荐复用
    byId: new Map()
  };

  const byId = (id) => catalog.byId.get(Number(id));
  const catOf = (slug) => catalog.categories.find((c) => c.slug === slug);

  const pid = (s) => 'p' + String(s).padStart(3, '0');

  /* ============ 状态 ============ */
  const KEY = 'shiwu:v1';

  const state = {
    // 购物车条目：{ itemId, productId, qty, p }
    // itemId = 后端 cart_items.id（登录态）；游客为 null，走本地模式。
    // p = 服务端返回的商品快照，目录没加载到该商品时用来兜底展示。
    cart: [],
    user: null,  // 后端返回的用户对象 { id, phone, nickname, role }
    token: null, // 后端签发的 JWT，访问需要登录的接口时放进 Authorization 头
    // 订单全部以服务端为准，这里只是运行时缓存，不写 localStorage：
    // loaded 表示拉过列表，list / total 是最近一次 GET /orders 的结果。
    orders: { loaded: false, list: [], total: 0, error: '' },
    order: null,       // 最近一次拿到的订单详情
    orderFresh: false, // true = 这份详情来自下单响应，可以直接渲染，不必再请求
    // 优惠券：可用券按商品小计实时查；我的券是手动加载的列表。
    usableCoupons: [],
    selectedCoupon: null, // 结算页选中的券 id（user_coupons.id）
    myCoupons: { loaded: false, list: [] }
  };

  function load() {
    try {
      const raw = localStorage.getItem(KEY);
      if (!raw) return;
      const data = JSON.parse(raw);
      // 这里不能按商品是否存在过滤：启动时后端目录还没加载完，
      // 那样会把用户的购物车全清掉。未知商品由 cartItems() 自己丢弃。
      // 兼容两代格式：旧版 {id, qty}，新版 {itemId, productId, qty, p}。
      if (Array.isArray(data.cart)) {
        state.cart = data.cart
          .map((i) => {
            if (!i) return null;
            if (i.productId != null) {
              return { itemId: i.itemId || null, productId: Number(i.productId), qty: Number(i.qty) || 0, p: i.p || null };
            }
            return i.id != null ? { itemId: null, productId: Number(i.id), qty: Number(i.qty) || 0, p: null } : null;
          })
          .filter((i) => i && i.qty > 0 && i.productId > 0);
      }
      // 旧版本把订单存在本地，现在订单在服务端，读到也直接丢弃不再恢复。
      if (data.user && data.user.phone) state.user = data.user;
      if (data.token) state.token = data.token;
    } catch (e) {
      /* 数据损坏就当没存过 */
    }
  }

  function save() {
    try {
      // 只持久化购物车和登录态；订单在服务端，不需要也不应该存本地。
      localStorage.setItem(KEY, JSON.stringify({
        cart: state.cart, user: state.user, token: state.token
      }));
    } catch (e) { /* 隐私模式下忽略 */ }
  }

  /* ============ 后端接口 ============ */
  // 同源部署时留空（nginx 把 /api 转发给 Go 后端）；本地起静态服务调试可改成
  // 'http://localhost:8080'，那时要靠后端 CORS 放行。
  const API_BASE = '';

  // 统一出口：处理 JSON 解析、错误外壳 {code,message}、以及 Authorization 头。
  // 后端失败用的是非 2xx + {"code":20001,"message":"..."}，所以这里按 HTTP 状态判成败，
  // 再把业务码挂到 error.code 上，交给调用方决定标在哪个字段。
  async function api(path, opts) {
    const o = opts || {};
    const headers = { Accept: 'application/json' };
    if (o.body !== undefined) headers['Content-Type'] = 'application/json';
    if (o.auth !== false && state.token) headers.Authorization = 'Bearer ' + state.token;

    const res = await fetch(API_BASE + path, {
      method: o.method || 'GET',
      headers,
      body: o.body === undefined ? undefined : JSON.stringify(o.body)
    });

    let data = null;
    try { data = await res.json(); } catch (e) { /* 502 之类会返回 HTML，忽略即可 */ }

    if (!res.ok) {
      const err = new Error((data && data.message) || ('请求失败（HTTP ' + res.status + '）'));
      err.code = data && data.code;
      err.status = res.status;
      throw err;
    }
    return data ? data.data : null;
  }

  /* ============ 数据归一化 ============ */
  // 后端 description 是一整段话，卡片上只要第一句，否则一行放不下。
  function firstSentence(text) {
    const s = String(text || '').trim();
    if (!s) return '';
    const m = s.match(/^[^。！？.!?]*[。！？.!?]?/);
    return (m ? m[0] : s).slice(0, 40);
  }

  function normCategory(c) {
    const meta = CAT_META[c.id] || CAT_FALLBACK;
    return {
      id: c.id,
      name: c.name,
      sort: c.sort || 0,
      slug: meta.slug,
      icon: meta.icon,
      tone: meta.tone,
      desc: meta.desc
    };
  }

  function normProduct(raw) {
    const c = catalog.categories.find((x) => x.id === raw.category_id);
    const offline = raw.status !== 1;
    return {
      id: raw.id,
      category_id: raw.category_id,
      name: raw.name,
      desc: raw.description || '',
      subtitle: firstSentence(raw.description),
      price_cents: raw.price_cents || 0,
      stock: raw.stock || 0,
      status: raw.status,
      sales: raw.sales || 0,
      cover_url: raw.cover_url || '',
      cat: c ? c.slug : CAT_FALLBACK.slug,
      icon: c ? c.icon : CAT_FALLBACK.icon,
      tone: c ? c.tone : CAT_FALLBACK.tone,
      offline: offline,
      tag: offline ? '已下架' : (raw.stock <= 0 ? '缺货' : '')
    };
  }

  function indexProducts(list) {
    list.forEach((p) => {
      catalog.byId.set(p.id, p);
      const i = catalog.products.findIndex((x) => x.id === p.id);
      if (i >= 0) catalog.products[i] = p;
      else catalog.products.push(p);
    });
  }

  // 启动时拉一次：分类 + 前 100 条在售商品，够购物车和关联推荐用。
  // 后端不可用时退回 data.js，页面还能打开（线上不该出现，留作本地调试兜底）。
  async function loadCatalog() {
    try {
      const cats = await api('/api/v1/categories', { auth: false });
      catalog.categories = (cats || []).map(normCategory);

      const page = await api('/api/v1/products?page=1&page_size=100', { auth: false });
      catalog.products = [];
      catalog.byId.clear();
      indexProducts((page.list || []).map(normProduct));
      catalog.total = page.total || catalog.products.length;
      catalog.live = true;
    } catch (e) {
      catalog.live = false;
      catalog.categories = MALL.categories.map((c) => ({
        id: c.id, name: c.name, sort: c.id, slug: c.slug, icon: c.icon, tone: c.slug, desc: c.desc
      }));
      catalog.products = MALL.products.map((p) => Object.assign({}, p, {
        tone: p.cat, offline: false, desc: p.desc
      }));
      catalog.byId.clear();
      indexProducts(catalog.products);
      catalog.total = catalog.products.length;
    }
    catalog.loaded = true;
  }

  /* ============ 派生数据 ============ */
  // 条目的展示键：登录态用 cart_items.id，游客用商品 id。
  // 购物车页的 +/-/移除按钮都带这个键。
  const entryKey = (e) => String(e.itemId != null ? e.itemId : e.productId);
  const findEntry = (key) => state.cart.find((e) => entryKey(e) === String(key));

  // 条目对应的商品：优先用本地目录（有完整分类/图标），没有再用服务端快照。
  function entryProduct(e) {
    const p = byId(e.productId);
    if (p) return p;
    if (e.p) {
      return Object.assign({
        desc: '', subtitle: '', sales: 0,
        offline: e.p.status !== 1,
        icon: CAT_FALLBACK.icon, tone: CAT_FALLBACK.tone, cat: CAT_FALLBACK.slug
      }, e.p, { id: e.productId });
    }
    return null;
  }

  const cartItems = () => state.cart
    .map((e) => {
      const p = entryProduct(e);
      return p ? { entry: e, key: entryKey(e), product: p, qty: e.qty, subtotal: p.price_cents * e.qty } : null;
    })
    .filter(Boolean);

  const cartCount = () => state.cart.reduce((n, i) => n + i.qty, 0);
  const cartTotal = () => cartItems().reduce((n, i) => n + i.subtotal, 0);

  /* ============ 订单（服务端） ============
   * 后端下单只按商品单价 × 数量算 total_cents，没有运费字段，
   * 所以前端也不再展示运费，避免「页面显示 212 元、订单实际 200 元」的错位。 */
  // force=false 时命中缓存就不再请求；订单列表页/详情页用 force=true 保证拿到最新状态。
  async function loadOrders(force) {
    if (!state.token) return;
    if (state.orders.loaded && !force) return;
    try {
      const page = await api('/api/v1/orders?page=1&page_size=50');
      state.orders.list = page.list || [];
      state.orders.total = page.total || 0;
      state.orders.error = '';
      state.orders.loaded = true;
    } catch (e) {
      if (e.status === 401) { clearAuth('登录已过期，请重新登录'); return; }
      // 不改 `loaded` 语义：失败也算拉过一次，避免每次进页面都卡在请求上；
      // 错误信息交给页面展示，别静默变成「暂无订单」骗用户。
      state.orders.loaded = true;
      state.orders.list = [];
      state.orders.total = 0;
      state.orders.error = e.message || '订单加载失败';
    }
  }

  async function loadOrderDetail(no) {
    if (!state.token) return;
    try {
      state.order = await api('/api/v1/orders/' + encodeURIComponent(no));
    } catch (e) {
      if (e.status === 401) clearAuth('登录已过期，请重新登录');
      state.order = null; // 404 也走这里：查不到 / 不是自己的单，统一「订单不存在」
    }
  }

  /* ============ 优惠券（服务端） ============ */
  // 结算页可用券：按当前商品小计实时查，门槛不够的后端已过滤掉。
  async function loadUsableCoupons(goods) {
    if (!state.token) { state.usableCoupons = []; return; }
    try {
      state.usableCoupons = await api('/api/v1/coupons/usable?total_cents=' + goods) || [];
      // 之前选中的券如果已不在可用列表（比如改了数量后门槛不够），自动取消选择
      if (state.selectedCoupon && !state.usableCoupons.some((c) => c.id === state.selectedCoupon)) {
        state.selectedCoupon = null;
      }
    } catch (e) {
      if (e.status === 401) { clearAuth('登录已过期，请重新登录'); return; }
      state.usableCoupons = [];
    }
  }

  async function loadMyCoupons(force) {
    if (!state.token) return;
    if (state.myCoupons.loaded && !force) return;
    try {
      const data = await api('/api/v1/coupons/me');
      state.myCoupons.list = (data && data.list) || [];
      state.myCoupons.loaded = true;
    } catch (e) {
      if (e.status === 401) { clearAuth('登录已过期，请重新登录'); return; }
      state.myCoupons.list = [];
      state.myCoupons.loaded = true;
    }
  }

  async function receiveCoupon(id) {
    try {
      await api('/api/v1/coupons/' + id + '/receive', { method: 'POST' });
      toast('领取成功');
      await loadMyCoupons(true);
      render();
    } catch (e) {
      if (e.status === 401) { clearAuth('登录已过期，请重新登录'); return; }
      toast(e.message || '领取失败');
    }
  }

  async function cancelOrder(no) {
    try {
      await api('/api/v1/orders/' + encodeURIComponent(no) + '/cancel', { method: 'POST' });
      toast('订单已取消，库存已退回');
      // 列表和详情都失效，清缓存后让 render 重新拉
      state.orders.loaded = false;
      state.order = null;
      render();
    } catch (e) {
      if (e.status === 401) { clearAuth('登录已过期，请重新登录'); return; }
      toast(e.message || '取消失败');
    }
  }

  /* ============ 模拟支付 ============ */
  // 演示环境：前端自己充当「支付平台」，按后端约定算 HMAC 签名调回调。
  // PAY_SECRET 必须和后端 .env 里的值一致；真实接入时这段要换成真正的支付 SDK。
  const PAY_SECRET = 'pay-e4d13aa817894b643c44148e';

  // 纯 JS 的 SHA-256 / HMAC。为什么不用 crypto.subtle：
  // 它只在安全上下文（https 或 localhost）暴露，本站是 http://IP 部署，
  // window.crypto.subtle 是 undefined；只用于演示签名，非真实安全场景。
  function hmacSha256Hex(secret, msg) {
    const K = [
      0x428a2f98,0x71374491,0xb5c0fbcf,0xe9b5dba5,0x3956c25b,0x59f111f1,0x923f82a4,0xab1c5ed5,
      0xd807aa98,0x12835b01,0x243185be,0x550c7dc3,0x72be5d74,0x80deb1fe,0x9bdc06a7,0xc19bf174,
      0xe49b69c1,0xefbe4786,0x0fc19dc6,0x240ca1cc,0x2de92c6f,0x4a7484aa,0x5cb0a9dc,0x76f988da,
      0x983e5152,0xa831c66d,0xb00327c8,0xbf597fc7,0xc6e00bf3,0xd5a79147,0x06ca6351,0x14292967,
      0x27b70a85,0x2e1b2138,0x4d2c6dfc,0x53380d13,0x650a7354,0x766a0abb,0x81c2c92e,0x92722c85,
      0xa2bfe8a1,0xa81a664b,0xc24b8b70,0xc76c51a3,0xd192e819,0xd6990624,0xf40e3585,0x106aa070,
      0x19a4c116,0x1e376c08,0x2748774c,0x34b0bcb5,0x391c0cb3,0x4ed8aa4a,0x5b9cca4f,0x682e6ff3,
      0x748f82ee,0x78a5636f,0x84c87814,0x8cc70208,0x90befffa,0xa4506ceb,0xbef9a3f7,0xc67178f2
    ];
    const utf8 = (s) => {
      const out = [];
      for (let i = 0; i < s.length; i++) {
        let c = s.charCodeAt(i);
        if (c >= 0xd800 && c < 0xdc00 && i + 1 < s.length) { // 代理对合并
          const c2 = s.charCodeAt(++i);
          c = 0x10000 + ((c - 0xd800) << 10) + (c2 - 0xdc00);
        }
        if (c < 0x80) out.push(c);
        else if (c < 0x800) out.push(0xc0 | (c >> 6), 0x80 | (c & 63));
        else if (c < 0x10000) out.push(0xe0 | (c >> 12), 0x80 | ((c >> 6) & 63), 0x80 | (c & 63));
        else out.push(0xf0 | (c >> 18), 0x80 | ((c >> 12) & 63), 0x80 | ((c >> 6) & 63), 0x80 | (c & 63));
      }
      return Uint8Array.from(out);
    };
    const sha256 = (data) => {
      const H = [0x6a09e667,0xbb67ae85,0x3c6ef372,0xa54ff53a,0x510e527f,0x9b05688c,0x1f83d9ab,0x5be0cd19];
      const len = data.length;
      const padded = new Uint8Array(Math.ceil((len + 9) / 64) * 64);
      padded.set(data);
      padded[len] = 0x80;
      const dv = new DataView(padded.buffer);
      dv.setUint32(padded.length - 8, Math.floor(len / 0x20000000));
      dv.setUint32(padded.length - 4, (len << 3) >>> 0);
      const w = new Uint32Array(64);
      const rr = (x, n) => (x >>> n) | (x << (32 - n));
      for (let off = 0; off < padded.length; off += 64) {
        for (let i = 0; i < 16; i++) w[i] = dv.getUint32(off + i * 4);
        for (let i = 16; i < 64; i++) {
          const s0 = rr(w[i-15],7) ^ rr(w[i-15],18) ^ (w[i-15] >>> 3);
          const s1 = rr(w[i-2],17) ^ rr(w[i-2],19) ^ (w[i-2] >>> 10);
          w[i] = (w[i-16] + s0 + w[i-7] + s1) >>> 0;
        }
        let a=H[0],b=H[1],c=H[2],d=H[3],e=H[4],f=H[5],g=H[6],h=H[7];
        for (let i = 0; i < 64; i++) {
          const S1 = rr(e,6) ^ rr(e,11) ^ rr(e,25);
          const ch = (e & f) ^ (~e & g);
          const t1 = (h + S1 + ch + K[i] + w[i]) >>> 0;
          const S0 = rr(a,2) ^ rr(a,13) ^ rr(a,22);
          const maj = (a & b) ^ (a & c) ^ (b & c);
          const t2 = (S0 + maj) >>> 0;
          h=g; g=f; f=e; e=(d+t1)>>>0; d=c; c=b; b=a; a=(t1+t2)>>>0;
        }
        H[0]=(H[0]+a)>>>0; H[1]=(H[1]+b)>>>0; H[2]=(H[2]+c)>>>0; H[3]=(H[3]+d)>>>0;
        H[4]=(H[4]+e)>>>0; H[5]=(H[5]+f)>>>0; H[6]=(H[6]+g)>>>0; H[7]=(H[7]+h)>>>0;
      }
      const out = new Uint8Array(32);
      const odv = new DataView(out.buffer);
      for (let i = 0; i < 8; i++) odv.setUint32(i * 4, H[i]);
      return out;
    };
    const sha256Hex = (data) => Array.from(sha256(data)).map((b) => b.toString(16).padStart(2, '0')).join('');
    // HMAC = H(opad || H(ipad || msg))
    const block = 64;
    let key = utf8(secret);
    // key 过长先压成 32 字节摘要（secret 很短，这条路径实际走不到，但逻辑要完整）
    if (key.length > block) key = utf8(sha256Hex(utf8(secret)).slice(0, 64));
    const ipad = new Uint8Array(block), opad = new Uint8Array(block);
    for (let i = 0; i < block; i++) {
      const kb = i < key.length ? key[i] : 0;
      ipad[i] = kb ^ 0x36; opad[i] = kb ^ 0x5c;
    }
    const innerInput = new Uint8Array(block + msg.length);
    innerInput.set(ipad);
    innerInput.set(utf8(msg), block);
    const innerHash = sha256(innerInput);
    const outerInput = new Uint8Array(block + 32);
    outerInput.set(opad);
    outerInput.set(innerHash, block);
    return sha256Hex(outerInput);
  }

  async function payOrder(no, totalCents) {
    // 拼接顺序必须和后端一致：order_no + amount + paid_at + nonce（都按十进制字符串拼）
    const paidAt = new Date().toISOString();
    const nonce = Math.random().toString(36).slice(2) + Date.now().toString(36);
    const sign = hmacSha256Hex(PAY_SECRET, no + String(totalCents) + paidAt + nonce);
    try {
      await api('/api/v1/payments/mock/notify', {
        method: 'POST',
        body: { order_no: no, amount_cents: totalCents, paid_at: paidAt, nonce: nonce, sign: sign }
      });
      toast('支付成功');
      state.orders.loaded = false;
      state.order = null;
      render();
    } catch (e) {
      if (e.status === 401) { clearAuth('登录已过期，请重新登录'); return; }
      toast(e.message || '支付失败');
    }
  }

  async function confirmOrder(no) {
    try {
      await api('/api/v1/orders/' + encodeURIComponent(no) + '/confirm', { method: 'POST' });
      toast('已确认收货');
      state.orders.loaded = false;
      state.order = null;
      render();
    } catch (e) {
      if (e.status === 401) { clearAuth('登录已过期，请重新登录'); return; }
      toast(e.message || '操作失败');
    }
  }

  /* ============ 购物车操作 ============ */
  // 登录态：购物车在服务端（POST 同商品自动累加）；游客：本地 localStorage。
  async function addToCart(id, qty) {
    const pidNum = Number(id);
    qty = Math.max(1, Number(qty) || 1);

    if (state.token) {
      try {
        const data = await api('/api/v1/cart/items', {
          method: 'POST',
          body: { product_id: pidNum, quantity: qty }
        });
        const line = state.cart.find((e) => e.itemId === data.id);
        if (line) line.qty = data.quantity;
        else state.cart.push({ itemId: data.id, productId: data.product_id, qty: data.quantity, p: null });
        save();
        updateBadge(true);
        const p = byId(pidNum);
        toast('已加入购物车 · ' + (p ? p.name : '商品'));
      } catch (e) {
        if (e.status === 401) clearAuth('登录已过期，请重新登录');
        else toast(e.message || '加入购物车失败');
      }
      return;
    }

    const p = byId(id);
    if (!p) return;
    const line = state.cart.find((i) => i.productId === p.id);
    if (line) {
      line.qty = Math.min(line.qty + qty, p.stock);
    } else {
      state.cart.push({ itemId: null, productId: p.id, qty: Math.min(qty, p.stock), p: null });
    }
    save();
    updateBadge(true);
    toast('已加入购物车 · ' + p.name + '（登录后同步到账户）');
  }

  async function setQty(key, qty) {
    const e = findEntry(key);
    if (!e) return;
    qty = Math.max(1, Number(qty) || 1);

    if (e.itemId != null && state.token) {
      try {
        const data = await api('/api/v1/cart/items/' + e.itemId, {
          method: 'PATCH',
          body: { quantity: qty }
        });
        e.qty = data.quantity;
      } catch (err) {
        // 库存不足 / 条目已被删：提示后拉一次服务端的真实数据
        toast(err.message || '修改数量失败');
        await syncCartFromServer();
        render();
        return;
      }
    } else {
      const p = byId(e.productId);
      e.qty = Math.max(1, Math.min(qty, p ? p.stock : 99));
    }
    save();
    updateBadge();
    render();
  }

  async function removeFromCart(key) {
    const e = findEntry(key);
    if (!e) return;
    if (e.itemId != null && state.token) {
      try {
        await api('/api/v1/cart/items/' + e.itemId, { method: 'DELETE' });
      } catch (err) {
        toast(err.message || '删除失败');
        return;
      }
    }
    state.cart = state.cart.filter((x) => x !== e);
    save();
    updateBadge();
    render();
  }

  // 登录后以服务端为准：先把游客期间攒的本地条目逐条 POST 到服务端
  // （同商品服务端自动累加），再 GET /cart 拉权威列表。
  async function syncCartFromServer() {
    if (!state.token) return;

    const pending = state.cart.filter((e) => e.itemId == null && e.qty > 0);
    let merged = 0;
    for (const e of pending) {
      try {
        const data = await api('/api/v1/cart/items', {
          method: 'POST',
          body: { product_id: e.productId, quantity: e.qty }
        });
        e.itemId = data.id;
        e.qty = data.quantity;
        merged++;
      } catch (err) {
        e.itemId = -1; // 库存不足等：放弃这条，不让合并卡住整个流程
      }
    }
    state.cart = state.cart.filter((e) => e.itemId !== -1);
    if (merged) toast('已同步 ' + merged + ' 件商品到账户购物车');

    try {
      const cart = await api('/api/v1/cart');
      state.cart = (cart.items || []).map((it) => ({
        itemId: it.id,
        productId: it.product_id,
        qty: it.quantity,
        p: it.product
          ? { name: it.product.name, cover_url: it.product.cover_url,
              price_cents: it.product.price_cents, stock: it.product.stock, status: it.product.status }
          : null
      }));
    } catch (err) {
      if (err.status === 401) {
        state.cart = [];
        clearAuth('登录已过期，请重新登录');
        return;
      }
      /* 拉取失败就保留合并后的本地视图，下次进购物车再试 */
    }
    save();
    updateBadge();
  }

  /* ============ 角标 / 顶栏 ============ */
  function updateBadge(pop) {
    const n = cartCount();
    ['#cart-badge', '#tab-badge'].forEach((sel) => {
      const el = $(sel);
      if (!el) return;
      el.textContent = n > 99 ? '99+' : n;
      el.hidden = n === 0;
      if (pop && n > 0) {
        el.classList.remove('pop');
        void el.offsetWidth;
        el.classList.add('pop');
      }
    });
  }

  // 后端注册时不接收昵称（RegisterReq 只有 phone / password），返回的 nickname 恒为空，
  // 所以展示名统一走这里兜底，避免出现「欢迎，」后面空一块。
  function displayName(u) {
    if (!u) return '';
    return u.nickname || ('用户' + String(u.phone || '').slice(-4));
  }

  // 统一清登录态：购物车跟着清空（服务端的那份还在，重新登录会拉回来）。
  function clearAuth(msg) {
    state.user = null;
    state.token = null;
    state.cart = [];
    state.selectedCoupon = null;
    state.usableCoupons = [];
    state.myCoupons = { loaded: false, list: [] };
    save();
    syncHeader();
    if (msg) toast(msg);
  }

  function syncHeader() {
    const userBtn = $('#user-btn');
    if (state.user) {
      userBtn.setAttribute('href', '#/login');
      userBtn.setAttribute('aria-label', displayName(state.user) + ' 的账户');
      userBtn.innerHTML = '<svg><use href="#i-user"></use></svg>' +
        '<span class="badge" style="background:var(--brand);font-size:9px">' +
        esc(displayName(state.user).slice(0, 1)) + '</span>';
    }
    updateBadge();
  }

  /* ============ Toast ============ */
  function toast(msg) {
    const root = $('#toast-root');
    const el = document.createElement('div');
    el.className = 'toast';
    el.innerHTML = icon('i-check') + '<span>' + esc(msg) + '</span>';
    root.appendChild(el);
    setTimeout(() => {
      el.classList.add('out');
      setTimeout(() => el.remove(), 260);
    }, 2200);
  }

  /* ============ 路由 ============ */
  function parseRoute() {
    const raw = location.hash.replace(/^#/, '') || '/';
    const qIndex = raw.indexOf('?');
    const path = qIndex >= 0 ? raw.slice(0, qIndex) : raw;
    const params = new URLSearchParams(qIndex >= 0 ? raw.slice(qIndex + 1) : '');
    return { path: path || '/', seg: path.split('/').filter(Boolean), params };
  }

  function go(hash) {
    if (location.hash === hash) { render(); return; }
    location.hash = hash;
  }

  // 列表和详情要先请求后端，所以 render 是异步的。
  // renderSeq 用来丢弃「点了 A 又立刻点 B」时那次过期的渲染结果。
  let renderSeq = 0;

  async function render() {
    const seq = ++renderSeq;
    const r = parseRoute();
    const seg = r.seg;
    maybeDemo(r);

    let html = '';
    if (seg.length === 0) {
      html = viewHome();
    } else if (seg[0] === 'list') {
      await loadListData(r.params);
      if (seq !== renderSeq) return;
      html = viewList();
    } else if (seg[0] === 'product') {
      await loadProductData(seg[1]);
      if (seq !== renderSeq) return;
      html = viewProduct();
    }
    else if (seg[0] === 'cart') html = viewCart();
    else if (seg[0] === 'checkout') {
      await loadUsableCoupons(cartTotal());
      if (seq !== renderSeq) return;
      html = viewCheckout();
    }
    else if (seg[0] === 'orders') {
      await loadOrders(true);
      if (seq !== renderSeq) return;
      html = viewOrders();
    } else if (seg[0] === 'order') {
      // 只有「刚下完单」这一次直接用 POST 响应渲染（响应体就是详情结构），
      // 其余入口（从列表点进来、刷新页面、改 hash）一律重新请求，
      // 否则订单在别处变了（比如后台发货），详情页还停在内存里的旧状态。
      const fresh = state.orderFresh && state.order && state.order.order_no === seg[1];
      state.orderFresh = false; // 一次性标记，用完立刻消费掉，避免被后续渲染复用
      if (!fresh) await loadOrderDetail(seg[1]);
      if (seq !== renderSeq) return;
      html = viewOrderDone(seg[1]);
    } else if (seg[0] === 'login') {
      // 账户页要显示累计消费和订单数，登录态下先确保订单列表已加载
      if (state.token) await loadOrders();
      if (seq !== renderSeq) return;
      html = viewLogin(r.params);
    } else if (seg[0] === 'coupons') {
      await loadMyCoupons(true);
      if (seq !== renderSeq) return;
      html = viewCoupons();
    }
    else if (seg[0] === 'admin') html = viewAdmin();
    else html = viewNotFound();

    app.innerHTML = html;
    syncNav(r);
    window.scrollTo({ top: 0, behavior: 'instant' in window ? 'instant' : 'auto' });
    if (seg[0] === 'admin') {
      loadCategories();
      loadCacheStats();
    }
    if (seg[0] === 'product') bindTabs();
  }

  function syncNav(r) {
    const key = r.seg[0] || 'home';
    $$('[data-nav]').forEach((a) => {
      const target = a.dataset.nav;
      const active = target === key ||
        (target === 'home' && key === 'home') ||
        (target === 'list' && (key === 'list' || key === 'product')) ||
        (target === 'orders' && (key === 'orders' || key === 'order'));
      a.classList.toggle('active', active);
    });
  }

  /* ============ 演示模式 ============
   * #/cart?demo=1 等地址会用预填数据展示购物车 / 登录态，
   * 方便快速查看页面效果；数据只在内存里，不写入 localStorage。
   * 订单不参与演示：它完全由服务端产生，伪造一份假订单只会让人分不清真假。 */
  let demoOn = false;

  function maybeDemo(r) {
    if (r.params.get('demo') !== '1') return;
    demoOn = true;
    // 演示数据也从真实商品里取，避免写死 id 在后端换数据后失效
    const pool = catalog.products;
    if (!state.cart.length && pool.length >= 3) {
      state.cart = [
        { itemId: null, productId: pool[0].id, qty: 1, p: null },
        { itemId: null, productId: pool[1].id, qty: 2, p: null },
        { itemId: null, productId: pool[2].id, qty: 1, p: null }
      ];
    }
    if (!state.user) {
      state.user = { phone: '13800000000', nickname: '演示用户', role: 'admin' };
    }
  }

  /* ============ 视图片段 ============ */
  function productCard(p) {
    const href = '#/product/' + p.id;
    const media = p.cover_url
      ? '<img class="pcard-img" src="' + esc(p.cover_url) + '" alt="' + esc(p.name) + '" loading="lazy">'
      : icon(p.icon, 'pcard-icon');
    const canBuy = !p.offline && p.stock > 0;
    return '' +
      '<article class="pcard' + (p.offline ? ' pcard--off' : '') + '">' +
        '<a class="pcard-media cat-' + p.tone + '" href="' + href + '" aria-label="' + esc(p.name) + '">' +
          media +
          (p.tag ? '<span class="pcard-tag">' + esc(p.tag) + '</span>' : '') +
          (canBuy
            ? '<span class="pcard-quick" data-action="add" data-id="' + p.id + '" role="button" tabindex="0">加入购物车</span>'
            : '') +
        '</a>' +
        '<div class="pcard-body">' +
          '<h3><a href="' + href + '">' + esc(p.name) + '</a></h3>' +
          (p.subtitle ? '<p class="pcard-sub">' + esc(p.subtitle) + '</p>' : '') +
          '<div class="pcard-foot">' +
            '<span class="price">' + yuan(p.price_cents) + '</span>' +
            (p.sales ? '<span class="sales">' + p.sales + ' 人已买</span>' : '<span class="sales">库存 ' + p.stock + '</span>') +
          '</div>' +
        '</div>' +
      '</article>';
  }

  function emptyState(iconName, title, desc, ctaText, ctaHref) {
    return '' +
      '<div class="empty">' +
        '<i>' + icon(iconName) + '</i>' +
        '<h3>' + esc(title) + '</h3>' +
        '<p>' + esc(desc) + '</p>' +
        (ctaText ? '<a class="btn btn--sm" href="' + ctaHref + '">' + esc(ctaText) + '</a>' : '') +
      '</div>';
  }

  function crumb(items) {
    return '<nav class="crumb">' + items.map((it, i) =>
      (i > 0 ? icon('i-arrow') : '') +
      (it.href ? '<a href="' + it.href + '">' + esc(it.text) + '</a>' : '<span>' + esc(it.text) + '</span>')
    ).join('') + '</nav>';
  }

  function stars(n) {
    let out = '<span class="stars">';
    for (let i = 0; i < 5; i++) {
      out += '<svg style="opacity:' + (i < Math.round(n) ? 1 : 0.22) + '"><use href="#i-star"></use></svg>';
    }
    return out + '</span>';
  }

  /* ============ 首页 ============ */
  function viewHome() {
    const products = catalog.products;
    const featured = products.slice(0, 8);
    const main = products[0];
    const mini = products[1];
    const heroArt = main
      ? '<a class="art-main cat-' + main.tone + '" href="#/product/' + main.id + '">' +
          (main.cover_url
            ? '<img class="art-img" src="' + esc(main.cover_url) + '" alt="' + esc(main.name) + '">'
            : icon(main.icon)) +
          '<div><div class="art-label">' + esc(main.name) + '</div>' +
            '<div class="art-price">' + yuan(main.price_cents) + ' · 本季主推</div></div>' +
        '</a>'
      : '<div class="art-main cat-home">' + icon('i-box') + '</div>';

    return '' +
    '<section class="hero">' +
      '<div class="wrap hero-grid">' +
        '<div>' +
          '<span class="hero-kicker">Autumn Selection 2026</span>' +
          '<h1>挑得慢一点，<br><span>用得久一点</span>。</h1>' +
          '<p class="hero-lead">我们从几十件日用里挑出这 ' + catalog.total + ' 件：不追爆款，不做堆料，' +
            '只留下那些「用过就回不去」的东西。每一件都亲手用过两个月以上。</p>' +
          '<div class="hero-actions">' +
            '<a class="btn" href="#/list">开始逛逛' + icon('i-arrow') + '</a>' +
            (main ? '<a class="btn btn--ghost" href="#/product/' + main.id + '">看主推单品</a>' : '') +
          '</div>' +
          '<div class="hero-stats">' +
            '<div><strong>' + catalog.total + '</strong><span>件在售好物</span></div>' +
            '<div><strong>' + catalog.categories.length + '</strong><span>个精选分类</span></div>' +
            '<div><strong>48h</strong><span>下单即发货</span></div>' +
          '</div>' +
        '</div>' +
        '<div class="hero-art">' +
          heroArt +
          '<div class="art-side">' +
            (mini
              ? '<a class="art-mini cat-' + mini.tone + '" href="#/product/' + mini.id + '">' +
                  (mini.cover_url ? '<img class="art-img" src="' + esc(mini.cover_url) + '" alt="' + esc(mini.name) + '">' : icon(mini.icon)) +
                '</a>'
              : '<a class="art-mini cat-digital" href="#/list">' + icon('i-grid') + '</a>') +
            '<div class="art-quote">“买得少一点，<br>但每件都用得久。”<em>SHIWU NOTES / 01</em></div>' +
          '</div>' +
          '<div class="art-float"><i>' + icon('i-truck') + '</i>满 199 顺丰包邮</div>' +
        '</div>' +
      '</div>' +
    '</section>' +

    '<section class="cats">' +
      '<div class="wrap">' +
        '<div class="cats-head">' +
          '<div><h2 class="section-title">按场景挑选</h2><p class="section-sub">' +
            catalog.categories.length + ' 个方向，覆盖日常的大部分时刻</p></div>' +
          '<a class="link-arrow" href="#/list">全部商品' + icon('i-arrow') + '</a>' +
        '</div>' +
        '<div class="cat-grid">' +
          catalog.categories.map((c) =>
            '<a class="cat-card" href="#/list?cat=' + c.slug + '">' +
              '<i class="cat-' + c.tone + '">' + icon(c.icon) + '</i>' +
              '<span><b>' + esc(c.name) + '</b><span>' + esc(c.desc) + '</span></span>' +
            '</a>'
          ).join('') +
        '</div>' +
      '</div>' +
    '</section>' +

    '<section class="section">' +
      '<div class="wrap">' +
        '<div class="cats-head">' +
          '<div><h2 class="section-title">本周精选</h2><p class="section-sub">编辑挑过一遍，再交给时间验证</p></div>' +
          '<a class="link-arrow" href="#/list">查看全部 ' + catalog.total + ' 件' + icon('i-arrow') + '</a>' +
        '</div>' +
        '<div class="grid-products">' + featured.map(productCard).join('') + '</div>' +
      '</div>' +
    '</section>' +

    '<section class="services">' +
      '<div class="wrap services-grid">' +
        MALL.services.map((s) =>
          '<div class="service"><i>' + icon(s.icon) + '</i><div><b>' + esc(s.title) + '</b><span>' + esc(s.desc) + '</span></div></div>'
        ).join('') +
      '</div>' +
    '</section>';
  }

  /* ============ 列表 ============ */
  // 列表走服务端分页/筛选/排序：GET /products?page&page_size&category_id&keyword&sort
  const LIST_PAGE_SIZE = 12;
  let listCtx = { list: [], total: 0, page: 1, cat: '', q: '', sort: 'default', error: null };

  async function loadListData(params) {
    const cat = params.get('cat') || '';
    const q = (params.get('q') || '').trim();
    const sort = params.get('sort') || 'default';
    const page = Math.max(1, Number(params.get('page')) || 1);
    const c = cat ? catOf(cat) : null;

    listCtx = { list: [], total: 0, page, cat, q, sort, error: null };

    const sp = new URLSearchParams();
    sp.set('page', String(page));
    sp.set('page_size', String(LIST_PAGE_SIZE));
    if (c) sp.set('category_id', String(c.id));
    if (q) sp.set('keyword', q);
    // 前端的排序值换成后端的枚举（见 dto.ListProductQuery 的 oneof）
    const sortMap = { sales: 'sales_desc', 'price-asc': 'price_asc', 'price-desc': 'price_desc', new: 'new' };
    if (sortMap[sort]) sp.set('sort', sortMap[sort]);

    try {
      const data = await api('/api/v1/products?' + sp.toString(), { auth: false });
      listCtx.list = (data.list || []).map(normProduct);
      listCtx.total = data.total || 0;
      indexProducts(listCtx.list);
    } catch (e) {
      listCtx.error = e.message || '商品加载失败';
    }
  }

  function viewList() {
    const { cat, q, sort, page, list, total, error } = listCtx;
    const cur = cat ? catOf(cat) : null;
    const sorts = [
      ['default', '综合'], ['sales', '销量'], ['price-asc', '价格 ↑'], ['price-desc', '价格 ↓']
    ];

    // 拼列表地址：任何筛选变化都回到第 1 页，否则第 3 页 + 新分类会落到空页
    const qs = (extra) => {
      const sp = new URLSearchParams();
      if (cat) sp.set('cat', cat);
      if (q) sp.set('q', q);
      Object.keys(extra || {}).forEach((k) => sp.set(k, extra[k]));
      const s = sp.toString();
      return '#/list' + (s ? '?' + s : '');
    };

    // 分类数量用启动时拉到的全量商品算，不用再发请求
    const countOf = (c) => catalog.products.filter((p) => !c || p.category_id === c.id).length;
    const pages = Math.max(1, Math.ceil(total / LIST_PAGE_SIZE));

    return '' +
    '<div class="wrap page">' +
      crumb([{ text: '首页', href: '#/' }, { text: cur ? cur.name : '全部商品' }]) +
      '<div class="page-head">' +
        '<h1>' + (q ? '搜索「' + esc(q) + '」' : cur ? cur.name : '全部商品') + '</h1>' +
        '<p>' + (cur ? cur.desc : catalog.total + ' 件经过时间筛选的日用好物') + '</p>' +
      '</div>' +
      '<div class="list-layout">' +
        '<aside class="filters">' +
          '<div class="filter-group">' +
            '<h4>分类</h4>' +
            '<a class="' + (!cat ? 'active' : '') + '" href="' + qs({ cat: '' }) + '">全部<em>' + countOf(null) + '</em></a>' +
            catalog.categories.map((c) =>
              '<a class="' + (cat === c.slug ? 'active' : '') + '" href="#/list?cat=' + c.slug + (q ? '&q=' + encodeURIComponent(q) : '') + '">' +
                esc(c.name) + '<em>' + countOf(c) + '</em></a>'
            ).join('') +
          '</div>' +
          '<div class="filter-group">' +
            '<h4>排序</h4>' +
            sorts.map((s) =>
              '<a class="' + (sort === s[0] ? 'active' : '') + '" href="' + qs({ sort: s[0] }) + '">' + s[1] + '</a>'
            ).join('') +
          '</div>' +
        '</aside>' +
        '<div>' +
          '<div class="list-toolbar">' +
            '<span class="list-count">共 ' + total + ' 件商品</span>' +
            '<div class="chips">' +
              sorts.map((s) =>
                '<a class="chip ' + (sort === s[0] ? 'active' : '') + '" href="' + qs({ sort: s[0] }) + '">' + s[1] + '</a>'
              ).join('') +
            '</div>' +
          '</div>' +
          (error
            ? emptyState('i-search', '商品加载失败', error, '重新加载', qs({}))
            : list.length
              ? '<div class="grid-products grid-products--list">' + list.map(productCard).join('') + '</div>' +
                (pages > 1
                  ? '<nav class="pager">' +
                      (page > 1 ? '<a href="' + qs({ page: page - 1 }) + '">上一页</a>' : '<span class="off">上一页</span>') +
                      Array.from({ length: pages }, (_, i) => i + 1).map((n) =>
                        '<a class="' + (n === page ? 'active' : '') + '" href="' + qs({ page: n }) + '">' + n + '</a>'
                      ).join('') +
                      (page < pages ? '<a href="' + qs({ page: page + 1 }) + '">下一页</a>' : '<span class="off">下一页</span>') +
                    '</nav>'
                  : '')
              : emptyState('i-search', '没有找到相关商品', '换个关键词，或者看看全部商品', '看看全部', '#/list')) +
        '</div>' +
      '</div>' +
    '</div>';
  }

  /* ============ 商品详情 ============ */
  let detailQty = 1;
  let detailCtx = { product: null, code: null, message: '' };

  // 详情单独查一次：列表接口不返回完整 description，而且下架商品要能识别出来
  async function loadProductData(id) {
    detailCtx = { product: null, code: null, message: '' };
    if (!id) return;
    try {
      const raw = await api('/api/v1/products/' + encodeURIComponent(id), { auth: false });
      detailCtx.product = normProduct(raw);
      indexProducts([detailCtx.product]);
    } catch (e) {
      detailCtx.code = e.code;
      detailCtx.message = e.message;
    }
  }

  function viewProduct() {
    const p = detailCtx.product;
    if (!p) {
      const offline = detailCtx.code === 30002;
      return '<div class="wrap page">' +
        emptyState(offline ? 'i-box' : 'i-search',
          offline ? '这件商品已下架' : '商品不存在',
          offline ? '同类好物还在，去看看别的' : (detailCtx.message || '链接可能已失效，或者商品已被删除'),
          '看看全部商品', '#/list') +
        '</div>';
    }

    detailQty = 1;
    const c = catOf(p.cat) || { name: '全部商品', slug: '' };
    const soldOut = p.offline || p.stock <= 0;

    return '' +
    '<div class="wrap page">' +
      crumb([
        { text: '首页', href: '#/' },
        { text: c.name, href: c.slug ? '#/list?cat=' + c.slug : '#/list' },
        { text: p.name }
      ]) +
      '<div class="pd-grid">' +
        '<div>' +
          '<div class="pd-media cat-' + p.tone + '">' +
            (p.cover_url
              ? '<img class="pd-img" src="' + esc(p.cover_url) + '" alt="' + esc(p.name) + '">'
              : icon(p.icon)) +
            (p.tag ? '<span class="pd-media-tag">' + esc(p.tag) + '</span>' : '') +
          '</div>' +
          '<div class="pd-thumbs">' +
            ['i-box', 'i-shield', 'i-truck'].map((n, i) =>
              '<div class="pd-thumb cat-' + p.tone + (i === 0 ? ' active' : '') + '">' + icon(i === 0 ? p.icon : n) + '</div>'
            ).join('') +
          '</div>' +
        '</div>' +
        '<div class="pd-info">' +
          '<h1>' + esc(p.name) + '</h1>' +
          (p.subtitle ? '<p class="pd-sub">' + esc(p.subtitle) + '</p>' : '') +
          '<div class="pd-rating">' +
            '<span style="color:var(--ink-3)">已售 ' + p.sales + ' 件 · 库存 ' + p.stock + ' 件' +
              (p.offline ? ' · 已下架' : '') + '</span>' +
          '</div>' +
          '<div class="pd-price">' +
            '<span class="unit">到手价</span>' +
            '<span class="price price--lg">' + yuan(p.price_cents) + '</span>' +
          '</div>' +
          '<p class="pd-desc">' + esc(p.desc || '这件商品还没有写描述。') + '</p>' +
          '<div class="pd-row">' +
            (soldOut
              ? '<span class="pd-stock">' + (p.offline ? '商品已下架' : '暂时缺货') + '</span>'
              : '<div class="qty">' +
                  '<button type="button" data-action="dq-dec" aria-label="减少">' + icon('i-minus') + '</button>' +
                  '<span id="dq">1</span>' +
                  '<button type="button" data-action="dq-inc" aria-label="增加">' + icon('i-plus') + '</button>' +
                '</div>' +
                '<span class="pd-stock">库存 ' + p.stock + ' 件 · 现货当天发</span>') +
          '</div>' +
          '<div class="pd-buy">' +
            (soldOut
              ? '<button class="btn" type="button" disabled>' + (p.offline ? '已下架' : '缺货') + '</button>'
              : '<button class="btn btn--ghost" data-action="add" data-id="' + p.id + '">' + icon('i-cart') + '加入购物车</button>' +
                '<button class="btn" data-action="buy" data-id="' + p.id + '">立即购买</button>') +
          '</div>' +
          '<div class="pd-assure">' +
            MALL.services.map((s) => '<div>' + icon(s.icon) + '<span>' + esc(s.title) + ' · ' + esc(s.desc) + '</span></div>').join('') +
          '</div>' +
        '</div>' +
      '</div>' +

      '<div class="pd-tabs">' +
        '<div class="tabs-head">' +
          '<button class="active" data-tab="desc">商品详情</button>' +
          '<button data-tab="spec">规格参数</button>' +
          '<button data-tab="review">用户评价</button>' +
        '</div>' +
        '<div class="tabs-body" id="tabs-body">' + tabBody(p, 'desc') + '</div>' +
      '</div>' +

      '<section class="section">' +
        '<div class="cats-head"><div><h2 class="section-title">你可能也喜欢</h2></div></div>' +
        '<div class="grid-products">' +
          (() => {
            const pool = catalog.products.filter((x) => x.id !== p.id && !x.offline);
            const same = pool.filter((x) => x.category_id === p.category_id);
            const others = pool.filter((x) => x.category_id !== p.category_id);
            return same.concat(others).slice(0, 4).map(productCard).join('');
          })() +
        '</div>' +
      '</section>' +
    '</div>';
  }

  function tabBody(p, tab) {
    const rows = [
      ['商品编号', String(p.id)],
      ['所属分类', (catOf(p.cat) || {}).name || '—'],
      ['单价', yuan(p.price_cents)],
      ['库存', p.stock + ' 件'],
      ['已售', p.sales + ' 件'],
      ['状态', p.offline ? '已下架' : '在售']
    ];
    const table = (list) => '<table class="spec-table"><tbody>' +
      list.map((r) => '<tr><td>' + esc(r[0]) + '</td><td>' + esc(r[1]) + '</td></tr>').join('') +
      '</tbody></table>';

    if (tab === 'spec') return table(rows);
    if (tab === 'review') {
      return '<div class="empty" style="padding:28px 0">' +
        '<i>' + icon('i-star') + '</i>' +
        '<h3>还没有评价</h3>' +
        '<p>评价接口还没做，等订单跑通后再接</p>' +
        '</div>';
    }
    return '<p class="pd-desc" style="margin-top:0">' + esc(p.desc || '这件商品还没有写描述。') + '</p>' +
      '<div style="margin-top:20px">' + table(rows.slice(0, 3)) + '</div>';
  }

  function bindTabs() {
    const head = $('.tabs-head');
    const body = $('#tabs-body');
    if (!head || !body || !detailCtx.product) return;
    const p = detailCtx.product;
    head.addEventListener('click', (e) => {
      const btn = e.target.closest('[data-tab]');
      if (!btn) return;
      $$('[data-tab]', head).forEach((b) => b.classList.toggle('active', b === btn));
      body.innerHTML = tabBody(p, btn.dataset.tab);
    });
  }

  /* ============ 购物车 ============ */
  function viewCart() {
    const items = cartItems();

    if (!items.length) {
      return '<div class="wrap page">' + crumb([{ text: '首页', href: '#/' }, { text: '购物车' }]) +
        '<div class="page-head"><h1>购物车</h1></div>' +
        emptyState('i-cart', '购物车还是空的', '挑几件喜欢的放进来', '去逛逛', '#/list') +
        '</div>';
    }

    const sub = cartTotal();

    return '' +
    '<div class="wrap page">' +
      crumb([{ text: '首页', href: '#/' }, { text: '购物车' }]) +
      '<div class="page-head"><h1>购物车</h1><p>共 ' + cartCount() + ' 件商品</p></div>' +
      '<div class="cart-layout">' +
        '<div>' +
          items.map((it) => {
            const p = it.product;
            const thumb = p.cover_url
              ? '<img src="' + esc(p.cover_url) + '" alt="' + esc(p.name) + '" loading="lazy">'
              : icon(p.icon);
            return '<div class="cart-line">' +
              '<a class="cart-thumb cat-' + p.tone + '" href="#/product/' + p.id + '">' + thumb + '</a>' +
              '<div>' +
                '<div class="cart-name"><a href="#/product/' + p.id + '">' + esc(p.name) + '</a></div>' +
                '<div class="cart-meta">' + esc(p.subtitle) + '</div>' +
                '<div class="cart-ctrl">' +
                  '<div class="qty">' +
                    '<button type="button" data-action="dec" data-id="' + it.key + '" aria-label="减少">' + icon('i-minus') + '</button>' +
                    '<span>' + it.qty + '</span>' +
                    '<button type="button" data-action="inc" data-id="' + it.key + '" aria-label="增加">' + icon('i-plus') + '</button>' +
                  '</div>' +
                  '<button class="cart-remove" data-action="remove" data-id="' + it.key + '">' + icon('i-trash') + '移除</button>' +
                '</div>' +
              '</div>' +
              '<div class="cart-price"><span class="price">' + yuan(it.subtotal) + '</span>' +
                '<small>' + yuan(p.price_cents) + ' × ' + it.qty + '</small></div>' +
            '</div>';
          }).join('') +
        '</div>' +
        '<aside class="summary">' +
          '<h3>订单摘要</h3>' +
          '<div class="summary-row"><span>商品小计</span><strong>' + yuan(sub) + '</strong></div>' +
          '<div class="summary-total"><span>合计</span><strong>' + yuan(sub) + '</strong></div>' +
          '<a class="btn btn--block" href="#/checkout">去结算' + icon('i-arrow') + '</a>' +
          '<p class="summary-note">金额以下单时服务端计算为准 · 支持 7 天无理由退换</p>' +
        '</aside>' +
      '</div>' +
    '</div>';
  }

  /* ============ 结算 ============ */
  // 结算页当前选中的券及其抵扣额。金额展示只是预估，落库一律以服务端返回为准。
  function selectedCouponObj() {
    if (!state.selectedCoupon) return null;
    return state.usableCoupons.find((c) => c.id === state.selectedCoupon) || null;
  }
  function selectedDiscount() {
    const c = selectedCouponObj();
    return c ? c.discount_cents : 0;
  }

  function couponPicker() {
    const list = state.usableCoupons;
    if (!list.length) {
      return '<p class="summary-note" style="text-align:left">暂无可用优惠券。可到「我的优惠券」页面看看是否有可领的券。</p>';
    }
    return '<div class="coupon-list">' +
      '<label class="coupon-opt' + (!state.selectedCoupon ? ' selected' : '') + '">' +
        '<input type="radio" name="coupon" value=""' + (!state.selectedCoupon ? ' checked' : '') + '>' +
        '<span class="coupon-opt-body"><b>不使用优惠券</b></span></label>' +
      list.map((c) =>
        '<label class="coupon-opt' + (state.selectedCoupon === c.id ? ' selected' : '') + '">' +
          '<input type="radio" name="coupon" value="' + c.id + '"' + (state.selectedCoupon === c.id ? ' checked' : '') + '>' +
          '<span class="coupon-opt-body"><b>' + esc(c.name) + '</b><small>立省 ' + yuan(c.discount_cents) + '</small></span>' +
        '</label>'
      ).join('') +
    '</div>';
  }

  function viewCheckout() {
    const items = cartItems();
    if (!items.length) {
      return '<div class="wrap page">' + crumb([{ text: '首页', href: '#/' }, { text: '结算' }]) +
        '<div class="page-head"><h1>结算</h1></div>' +
        emptyState('i-bag', '没有可结算的商品', '先去挑几件吧', '去逛逛', '#/list') + '</div>';
    }
    if (!state.user || !state.token) {
      return '<div class="wrap page">' + crumb([{ text: '首页', href: '#/' }, { text: '结算' }]) +
        '<div class="page-head"><h1>结算</h1></div>' +
        emptyState('i-user', '请先登录', '登录后才能提交订单，本演示不会发送任何短信', '去登录', '#/login?next=/checkout') +
        '</div>';
    }

    const sub = cartTotal();
    const u = state.user;

    return '' +
    '<div class="wrap page">' +
      crumb([{ text: '首页', href: '#/' }, { text: '购物车', href: '#/cart' }, { text: '结算' }]) +
      '<div class="page-head"><h1>确认订单</h1></div>' +
      '<div class="checkout-layout">' +
        '<form id="checkout-form" novalidate>' +
          '<div class="card">' +
            '<h3><span class="step">1</span>订单信息</h3>' +
            '<div class="form-grid">' +
              '<div class="field field--full"><label>下单账号</label>' +
                '<input value="' + esc(displayName(u)) + ' · ' + esc(u.phone || '') + '" readonly></div>' +
              '<div class="field field--full"><label for="ck-remark">订单备注（选填）</label>' +
                '<textarea id="ck-remark" name="remark" maxlength="255" placeholder="例如：工作日送达、放门卫"></textarea><span class="err"></span></div>' +
            '</div>' +
            '<p class="summary-note" style="text-align:left;margin-top:4px">演示环境不收集收货地址，订单只记录商品和备注。</p>' +
          '</div>' +
          '<div class="card">' +
            '<h3><span class="step">2</span>商品清单</h3>' +
            items.map((it) =>
              '<div class="mini-line">' +
                '<span class="mini-thumb cat-' + it.product.tone + '">' + (it.product.cover_url
                  ? '<img src="' + esc(it.product.cover_url) + '" alt="' + esc(it.product.name) + '" loading="lazy">'
                  : icon(it.product.icon)) + '</span>' +
                '<div><b>' + esc(it.product.name) + '</b><span>' + yuan(it.product.price_cents) + ' × ' + it.qty + '</span></div>' +
                '<span class="price">' + yuan(it.subtotal) + '</span>' +
              '</div>'
            ).join('') +
          '</div>' +
          '<div class="card">' +
            '<h3><span class="step">3</span>优惠券</h3>' +
            couponPicker() +
          '</div>' +
          '<div class="card">' +
            '<h3><span class="step">4</span>支付方式</h3>' +
            '<div class="summary-row"><span>暂未接入支付，提交后订单为「待支付」</span><strong>' + icon('i-check') + '</strong></div>' +
          '</div>' +
        '</form>' +
        '<aside class="summary">' +
          '<h3>应付金额</h3>' +
          '<div class="summary-row"><span>商品小计</span><strong>' + yuan(sub) + '</strong></div>' +
          '<div class="summary-row" data-coupon-row style="color:var(--accent);' + (selectedDiscount() ? '' : 'display:none') + '"><span>优惠券抵扣</span><strong>-' + yuan(selectedDiscount()) + '</strong></div>' +
          '<div class="summary-total"><span>合计</span><strong>' + yuan(Math.max(0, sub - selectedDiscount())) + '</strong></div>' +
          '<button class="btn btn--block" id="submit-order" type="submit" form="checkout-form">提交订单</button>' +
          '<p class="summary-note">金额由服务端按商品现价重算，优惠以服务端核算为准<br>库存不足会直接拒绝，不会超卖</p>' +
        '</aside>' +
      '</div>' +
    '</div>';
  }

  // 提交订单：只把 product_id / quantity / remark 发给后端，
  // 金额、单号、状态全部用后端返回值——前端算出来的金额一律不参与落库。
  let placing = false;

  async function placeOrder(form) {
    if (placing) return;
    const items = cartItems();
    if (!items.length) {
      toast('购物车是空的');
      return;
    }

    const fd = new FormData(form);
    const remark = String(fd.get('remark') || '').trim();
    const btn = $('#submit-order');

    placing = true;
    if (btn) { btn.disabled = true; btn.textContent = '提交中…'; }

    try {
      const body = {
        items: items.map((it) => ({ product_id: it.product.id, quantity: it.qty })),
        remark: remark
      };
      if (state.selectedCoupon) body.coupon_id = state.selectedCoupon;
      const data = await api('/api/v1/orders', { method: 'POST', body });
      // 后端已在事务里把结算过的商品行从购物车删掉，这里清本地视图再拉一次权威数据。
      state.cart = [];
      state.selectedCoupon = null; // 券已核销，清掉选择，下次结算重新拉可用券
      save();
      updateBadge();
      state.orders.loaded = false;
      state.order = data;         // 下单响应就是详情，进去先直接渲染这一份
      state.orderFresh = true;
      go('#/order/' + data.order_no);
      syncCartFromServer();
    } catch (err) {
      if (err.status === 401) {
        clearAuth('登录已过期，请重新登录');
        return;
      }
      toast(err.message || '下单失败');
      // 库存不足 / 商品下架：以服务端为准刷新目录和购物车，避免用户对着旧库存反复点
      if (err.code === 30003 || err.code === 30001 || err.code === 30002) {
        await loadCatalog();
        await syncCartFromServer();
        render();
      }
    } finally {
      placing = false;
      if (btn) { btn.disabled = false; btn.textContent = '提交订单'; }
    }
  }

  /* ============ 下单成功 / 订单详情 ============ */
  // 订单明细缩略图：后端给了 cover_url 就用图，没有就退回图标占位。
  function orderThumb(item, cls) {
    const inner = item.cover_url
      ? '<img src="' + esc(item.cover_url) + '" alt="' + esc(item.product_name) + '" loading="lazy">'
      : icon('i-box');
    return '<span class="' + cls + '">' + inner + '</span>';
  }

  function viewOrderDone(no) {
    const o = state.order && state.order.order_no === no ? state.order : null;
    if (!o) return viewNotFound();
    const st = statusMeta(o.status);
    const isNew = o.status === 10;

    return '' +
    '<div class="wrap page">' +
      '<div class="success">' +
        '<i>' + icon(o.status === 90 ? 'i-box' : 'i-check') + '</i>' +
        '<h1>' + (isNew ? '订单已提交' : '订单详情') + '</h1>' +
        '<p>' + (isNew
          ? '库存已锁定' + (o.pay_deadline ? '，请在 ' + fmtDate(o.pay_deadline) + ' 前完成支付' : '') +
            '。超时未支付的订单会被系统自动关闭。'
          : '当前状态：' + st.text) + '</p>' +
        '<div class="order-no">' + esc(o.order_no) + '</div>' +
        '<div class="success-actions">' +
          (isNew
            ? '<button class="btn" data-action="mock-pay" data-no="' + esc(o.order_no) + '" data-amount="' + o.total_cents + '">模拟支付</button>' +
              '<button class="btn btn--ghost" data-action="cancel-order" data-no="' + esc(o.order_no) + '">取消订单</button>'
            : (o.status === 30
              ? '<button class="btn" data-action="confirm-order" data-no="' + esc(o.order_no) + '">确认收货</button>'
              : '')) +
          '<a class="btn' + (isNew ? ' btn--ghost' : '') + '" href="#/orders">查看我的订单</a>' +
          '<a class="btn btn--ghost" href="#/list">继续逛逛</a>' +
        '</div>' +
      '</div>' +
      '<div class="summary" style="max-width:560px;margin:0 auto;position:static">' +
        '<h3>订单内容</h3>' +
        (o.items || []).map((it) =>
          '<div class="mini-line">' +
            orderThumb(it, 'mini-thumb') +
            '<div><b>' + esc(it.product_name) + '</b><span>' + yuan(it.price_cents) + ' × ' + it.quantity + '</span></div>' +
            '<span class="price">' + yuan(it.subtotal_cents) + '</span>' +
          '</div>'
        ).join('') +
        (o.goods_cents != null && o.goods_cents !== o.total_cents
          ? '<div class="summary-row"><span>商品小计</span><strong>' + yuan(o.goods_cents) + '</strong></div>' +
            '<div class="summary-row" style="color:var(--accent)"><span>优惠券抵扣</span><strong>-' + yuan(o.goods_cents - o.total_cents) + '</strong></div>'
          : '') +
        '<div class="summary-total"><span>合计</span><strong>' + yuan(o.total_cents) + '</strong></div>' +
        // POST /orders 的响应没有 created_at（只有 GET 详情才有），刚下完单就先不显示这一行
        (o.created_at ? '<div class="summary-row" style="margin-top:14px"><span>下单时间</span><strong>' + fmtDate(o.created_at) + '</strong></div>' : '') +
        (o.paid_at ? '<div class="summary-row"><span>支付时间</span><strong>' + fmtDate(o.paid_at) + '</strong></div>' : '') +
        (o.remark ? '<div class="summary-row"><span>备注</span><strong style="text-align:right;max-width:60%">' + esc(o.remark) + '</strong></div>' : '') +
      '</div>' +
    '</div>';
  }

  function statusMeta(s) {
    const map = {
      10: { text: '待支付', cls: 'status--pending' },
      20: { text: '已支付', cls: '' },
      30: { text: '已发货', cls: '' },
      40: { text: '已完成', cls: 'status--done' },
      90: { text: '已取消', cls: 'status--cancelled' }
    };
    return map[s] || { text: '未知', cls: '' };
  }

  /* ============ 订单列表（GET /orders） ============ */
  function viewOrders() {
    if (!state.user || !state.token) {
      return '<div class="wrap page">' + crumb([{ text: '首页', href: '#/' }, { text: '我的订单' }]) +
        '<div class="page-head"><h1>我的订单</h1></div>' +
        emptyState('i-user', '登录后查看订单', '订单与账户绑定，登录即可查看历史记录', '去登录', '#/login?next=/orders') +
        '</div>';
    }
    if (state.orders.error) {
      return '<div class="wrap page">' + crumb([{ text: '首页', href: '#/' }, { text: '我的订单' }]) +
        '<div class="page-head"><h1>我的订单</h1></div>' +
        '<div class="empty"><i>' + icon('i-box') + '</i>' +
          '<h3>订单加载失败</h3><p>' + esc(state.orders.error) + '</p>' +
          '<button class="btn btn--sm" data-action="reload-orders">重新加载</button></div>' +
        '</div>';
    }
    if (!state.orders.list.length) {
      return '<div class="wrap page">' + crumb([{ text: '首页', href: '#/' }, { text: '我的订单' }]) +
        '<div class="page-head"><h1>我的订单</h1><p>' + esc(displayName(state.user)) + '，还没有下过单</p></div>' +
        emptyState('i-box', '暂无订单', '挑一件顺手的，让日常轻一点', '去逛逛', '#/list') + '</div>';
    }

    return '' +
    '<div class="wrap page">' +
      crumb([{ text: '首页', href: '#/' }, { text: '我的订单' }]) +
      '<div class="page-head"><h1>我的订单</h1><p>共 ' + state.orders.total + ' 笔</p></div>' +
      state.orders.list.map((o) => {
        const st = statusMeta(o.status);
        const items = o.items || [];
        const qty = items.reduce((n, i) => n + i.quantity, 0);
        return '<div class="order-card">' +
          '<div class="order-head">' +
            '<b>' + esc(o.order_no) + '</b>' +
            '<span>' + fmtDate(o.created_at) + '</span>' +
            '<span class="status ' + st.cls + '">' + st.text + '</span>' +
          '</div>' +
          '<div class="order-body">' +
            '<div class="order-items">' +
              items.slice(0, 5).map((it) => orderThumb(it, 'order-thumb')).join('') +
              (items.length > 5 ? '<span class="order-thumb" style="background:var(--line-soft);font-size:12px">+' + (items.length - 5) + '</span>' : '') +
            '</div>' +
            '<div class="order-total">共 ' + qty + ' 件<strong>' + yuan(o.total_cents) + '</strong></div>' +
          '</div>' +
          '<div class="order-actions">' +
            (o.status === 10
              ? '<button class="btn btn--sm" data-action="mock-pay" data-no="' + esc(o.order_no) + '" data-amount="' + o.total_cents + '">模拟支付</button>' +
                '<button class="btn btn--sm btn--ghost" data-action="cancel-order" data-no="' + esc(o.order_no) + '">取消订单</button>'
              : '') +
            (o.status === 30
              ? '<button class="btn btn--sm" data-action="confirm-order" data-no="' + esc(o.order_no) + '">确认收货</button>'
              : '') +
            '<a class="btn btn--sm btn--ghost" href="#/order/' + esc(o.order_no) + '">订单详情</a>' +
          '</div>' +
        '</div>';
      }).join('') +
    '</div>';
  }

  function fmtDate(ts) {
    const d = new Date(ts);
    if (isNaN(d.getTime())) return ''; // 后端字段缺失时兜底，别把 NaN 打到页面上
    const p = (n) => String(n).padStart(2, '0');
    return d.getFullYear() + '-' + p(d.getMonth() + 1) + '-' + p(d.getDate()) + ' ' + p(d.getHours()) + ':' + p(d.getMinutes());
  }

  /* ============ 登录 / 账户 ============ */
  const couponStatusMeta = {
    1: { text: '待使用', cls: 'status--pending' },
    2: { text: '已使用', cls: 'status--done' },
    3: { text: '已过期', cls: 'status--cancelled' }
  };

  function viewCoupons() {
    if (!state.user || !state.token) {
      return '<div class="wrap page">' + crumb([{ text: '首页', href: '#/' }, { text: '我的优惠券' }]) +
        '<div class="page-head"><h1>我的优惠券</h1></div>' +
        emptyState('i-user', '登录后查看优惠券', '领券和用券都与账户绑定', '去登录', '#/login?next=/coupons') +
        '</div>';
    }
    const list = state.myCoupons.list;
    return '' +
    '<div class="wrap page">' +
      crumb([{ text: '首页', href: '#/' }, { text: '我的优惠券' }]) +
      '<div class="page-head"><h1>我的优惠券</h1><p>下单时在结算页选择，系统按商品现价自动核算</p></div>' +
      '<div class="card" style="margin-bottom:18px">' +
        '<h3>领券</h3>' +
        '<p class="summary-note" style="text-align:left">管理员在后台创建优惠券后，把券 ID 填在下面即可领取。</p>' +
        '<div class="coupon-redeem">' +
          '<input id="coupon-id-input" inputmode="numeric" placeholder="输入优惠券 ID，如 1">' +
          '<button class="btn" data-action="receive-coupon">领取</button>' +
        '</div>' +
      '</div>' +
      (list.length
        ? '<div class="coupon-grid">' + list.map((c) => {
            const st = couponStatusMeta[c.status] || { text: '未知', cls: '' };
            return '<div class="coupon-card ' + st.cls + '">' +
              '<div class="coupon-amount"><span>¥</span>' + yuan(c.discount_cents).replace('¥', '') + '</div>' +
              '<div class="coupon-info">' +
                '<b>' + esc(c.name) + '</b>' +
                '<small>券 ID ' + c.coupon_id + ' · 满 ' + yuan(c.threshold_cents) + ' 可用</small>' +
                '<small>有效期至 ' + fmtDate(c.valid_until) + '</small>' +
              '</div>' +
              '<span class="status ' + st.cls + '">' + st.text + '</span>' +
            '</div>';
          }).join('') + '</div>'
        : emptyState('i-star', '还没有优惠券', '在上面的输入框填券 ID 领一张试试', '去逛逛', '#/list')) +
    '</div>';
  }

  function viewLogin(params) {
    if (state.user) {
      const u = state.user;
      // 只是展示用的估算：取最近 50 笔（loadOrders 的 page_size），排除已取消
      const spent = state.orders.list.filter((o) => o.status !== 90).reduce((n, o) => n + o.total_cents, 0);
      return '' +
      '<div class="wrap page">' +
        '<div class="auth-wrap">' +
          '<div class="auth-card">' +
            '<div class="account">' +
              '<div class="avatar">' + esc(displayName(u).slice(0, 1)) + '</div>' +
              '<div><div class="account-name">' + esc(displayName(u)) + '</div>' +
                '<div class="account-meta">' + esc(u.phone) + ' · ' + (u.role === 'admin' ? '管理员' : '普通会员') + '</div></div>' +
            '</div>' +
            '<div style="display:grid;grid-template-columns:1fr 1fr;gap:12px;margin-top:28px;padding-top:24px;border-top:1px solid var(--line-soft)">' +
              '<div><div class="account-meta">累计消费</div><div class="price" style="font-size:22px">' + yuan(spent) + '</div></div>' +
              '<div><div class="account-meta">订单数</div><div class="price" style="font-size:22px">' + state.orders.total + '</div></div>' +
            '</div>' +
            '<a class="btn btn--block" href="#/orders" style="margin-top:26px">查看我的订单</a>' +
            '<a class="btn btn--block btn--ghost" href="#/coupons" style="margin-top:10px">我的优惠券</a>' +
            (u.role === 'admin' ? '<a class="btn btn--block btn--ghost" href="#/admin" style="margin-top:10px">进入后台</a>' : '') +
            '<button class="btn btn--block btn--ghost" data-action="logout" style="margin-top:10px">退出登录</button>' +
          '</div>' +
        '</div>' +
      '</div>';
    }

    const mode = params.get('mode') === 'register' ? 'register' : 'login';
    const next = params.get('next') || '';

    return '' +
    '<div class="wrap page">' +
      '<div class="auth-wrap">' +
        '<div class="auth-tabs">' +
          '<button class="' + (mode === 'login' ? 'active' : '') + '" data-action="auth-mode" data-mode="login">登录</button>' +
          '<button class="' + (mode === 'register' ? 'active' : '') + '" data-action="auth-mode" data-mode="register">注册</button>' +
        '</div>' +
        '<div class="auth-card">' +
          '<h1>' + (mode === 'login' ? '欢迎回来' : '创建账户') + '</h1>' +
          '<p class="lead">' + (mode === 'login'
            ? '登录后可以查看账户信息，账号数据保存在服务器。'
            : '手机号 + 密码即可注册，注册后自动登录。') + '</p>' +
          '<form id="auth-form" data-mode="' + mode + '" data-next="' + esc(next) + '" novalidate>' +
            // 昵称不再收集：后端 RegisterReq 只接收 phone / password，传了也会被丢弃。
            '<div class="field"><label for="au-phone">手机号</label>' +
              '<input id="au-phone" name="phone" inputmode="numeric" maxlength="11" placeholder="11 位手机号"><span class="err"></span></div>' +
            '<div class="field"><label for="au-pass">密码</label>' +
              '<input id="au-pass" type="password" name="password" placeholder="8-12 位" maxlength="12" autocomplete="' +
                (mode === 'login' ? 'current-password' : 'new-password') + '"><span class="err"></span></div>' +
            '<p class="form-err" role="alert"></p>' +
            '<button class="btn btn--block" type="submit">' + (mode === 'login' ? '登录' : '注册并登录') + '</button>' +
          '</form>' +
          '<p class="auth-foot">' + (mode === 'login'
            ? '还没有账户？<a href="#/login?mode=register' + (next ? '&next=' + encodeURIComponent(next) : '') + '">立即注册</a>'
            : '已有账户？<a href="#/login' + (next ? '?next=' + encodeURIComponent(next) : '') + '">直接登录</a>') +
          '</p>' +
          '<p class="auth-foot" style="margin-top:8px;color:var(--ink-3)">密码 8-12 位（与后端校验一致）。<br>登录后购物车与订单都保存在服务器。</p>' +
        '</div>' +
      '</div>' +
    '</div>';
  }

  async function doAuth(form) {
    const mode = form.dataset.mode;
    const phone = form.elements.phone;
    const pass = form.elements.password;
    const errBox = form.querySelector('.form-err');
    const submit = form.querySelector('button[type="submit"]');
    let ok = true;

    const mark = (input, good, msg) => {
      input.classList.toggle('invalid', !good);
      const err = input.closest('.field').querySelector('.err');
      if (err) err.textContent = good ? '' : msg;
      if (!good) ok = false;
    };
    const setErr = (msg) => { if (errBox) errBox.textContent = msg || ''; };

    setErr('');
    mark(phone, /^1[3-9]\d{9}$/.test(phone.value.trim()), '请输入有效的 11 位手机号');
    // 长度对齐后端 binding：min=8,max=12。前端放宽或收紧都会在提交时被后端 400 打回。
    const pw = pass.value;
    mark(pass, pw.length >= 8 && pw.length <= 12, '密码需 8-12 位');

    if (!ok) return;

    const p = phone.value.trim();
    const label = mode === 'login' ? '登录' : '注册';
    const idleText = submit.textContent;   // 恢复时用原按钮文案（注册页是「注册并登录」）
    submit.disabled = true;
    submit.textContent = label + '中…';

    try {
      // 注册接口只返回用户信息、不返回 token，所以注册成功后立刻再登录一次拿 token。
      if (mode === 'register') {
        await api('/api/v1/auth/register', { method: 'POST', body: { phone: p, password: pw }, auth: false });
      }
      const data = await api('/api/v1/auth/login', { method: 'POST', body: { phone: p, password: pw }, auth: false });
      state.token = data.token;
      state.user = data.user;
      save();
      syncHeader();
      // 登录成功先把游客购物车合并到服务端，再跳转，
      // 否则跳去购物车页时角标还是合并前的数量。
      await syncCartFromServer();
      toast(mode === 'login' ? '登录成功' : '注册成功，已自动登录');

      const next = form.dataset.next;
      go(next ? '#/' + next.replace(/^\//, '') : '#/');
    } catch (e) {
      // 业务码映射到具体字段，比把错误笼统丢在表单底部有用。
      if (e.code === 20001) mark(phone, false, e.message);          // 手机号已注册
      else if (e.code === 20003 || e.status === 401) mark(pass, false, e.message); // 手机号或密码错误
      else setErr(e.message);
      submit.disabled = false;
      submit.textContent = idleText;
    }
  }

  // 刷新页面后本地只剩 token 和一份旧的用户快照，用 /users/me 跟后端核对一次。
  // token 过期或被改过会返回 401，这时直接清掉登录态，
  // 否则界面会显示「已登录」，但点任何需要鉴权的接口都是 401。
  async function refreshMe() {
    if (!state.token) return;
    const onLoginPage = parseRoute().seg[0] === 'login';
    try {
      const u = await api('/api/v1/users/me');
      if (u && u.phone) {
        state.user = u;
        save();
        syncHeader();
        // token 仍有效：把服务端购物车拉回来（顺带合并游客期间的本地条目）
        await syncCartFromServer();
      }
    } catch (e) {
      if (e.status === 401) {
        clearAuth();
      }
    }
    if (onLoginPage) render();
  }

  /* ============ 后台 ============ */
  let catCache = null;   // null = 加载中；{ list, live }
  function viewAdmin() {
    if (!state.user) {
      return '<div class="wrap page">' + crumb([{ text: '首页', href: '#/' }, { text: '后台' }]) +
        '<div class="page-head"><h1>后台</h1></div>' +
        emptyState('i-user', '需要管理员身份', '当前账号没有管理员权限，需在后端把该账号 role 改成 admin', '去登录', '#/login?next=/admin') + '</div>';
    }
    if (state.user.role !== 'admin') {
      return '<div class="wrap page">' + crumb([{ text: '首页', href: '#/' }, { text: '后台' }]) +
        '<div class="page-head"><h1>后台</h1></div>' +
        emptyState('i-shield', '没有访问权限', '当前账号不是管理员，可用 ?demo=1 预览后台界面', '切换账号', '#/login') + '</div>';
    }

    return '' +
    '<div class="wrap page">' +
      crumb([{ text: '首页', href: '#/' }, { text: '后台' }]) +
      '<div class="page-head"><h1>后台管理</h1><p>分类数据来自后端，缓存指标实时读取 Redis 商品详情缓存统计</p></div>' +
      '<section class="card cache-panel">' +
        '<div class="cache-panel-head"><div><h3>商品详情缓存</h3><p>数据来自 <code>GET /api/v1/admin/cache/stats</code></p></div>' +
          '<button class="btn btn--ghost btn--sm" type="button" data-action="refresh-cache-stats">刷新</button></div>' +
        '<div id="cache-stats" class="cache-stats"><p class="summary-note" style="text-align:left;margin:0">统计加载中…</p></div>' +
      '</section>' +
      '<div class="checkout-layout" style="grid-template-columns:1fr 320px">' +
        '<div class="card">' +
          '<h3>全部分类</h3>' +
          '<div id="cat-table">' + '<p style="color:var(--ink-3);font-size:13px">加载中…</p>' + '</div>' +
        '</div>' +
        '<aside class="card" style="position:sticky;top:96px">' +
          '<h3>新增分类</h3>' +
          '<form id="cat-form" novalidate>' +
            '<div class="field"><label for="cat-name">名称</label><input id="cat-name" name="name" maxlength="64" placeholder="例如：户外装备"><span class="err"></span></div>' +
            '<div class="field" style="margin-top:14px"><label for="cat-sort">排序（越小越前）</label><input id="cat-sort" name="sort" inputmode="numeric" value="0"><span class="err"></span></div>' +
            '<button class="btn btn--block" type="submit" style="margin-top:18px">创建</button>' +
          '</form>' +
          '<p class="summary-note" id="api-status" style="text-align:left;margin-top:16px">· 检查接口中…</p>' +
        '</aside>' +
      '</div>' +
    '</div>';
  }

  async function loadCacheStats() {
    const box = $('#cache-stats');
    if (!box) return;
    box.innerHTML = '<p class="summary-note" style="text-align:left;margin:0">统计加载中…</p>';
    try {
      const s = await api('/api/v1/admin/cache/stats');
      if (!box.isConnected) return;
      const rate = Math.round((Number(s.hit_rate) || 0) * 1000) / 10;
      box.innerHTML = [
        cacheMetric('缓存命中', Number(s.hits) || 0),
        cacheMetric('缓存未命中', Number(s.misses) || 0),
        cacheMetric('命中率', rate + '%'),
        cacheMetric('空值命中', Number(s.empty_hits) || 0)
      ].join('');
    } catch (e) {
      if (!box.isConnected) return;
      box.innerHTML = '<p class="summary-note" style="text-align:left;margin:0;color:var(--accent)">缓存统计读取失败：' + esc(e.message) + '</p>';
    }
  }

  function cacheMetric(label, value) {
    return '<div class="cache-metric"><span>' + esc(label) + '</span><strong>' + esc(value) + '</strong></div>';
  }

  async function loadCategories() {
    const table = $('#cat-table');
    if (!table) return;
    // 启动时已经拉过分类，先用它渲染，再尝试刷新一次拿最新数据
    catCache = {
      list: catalog.categories.map((c) => ({ id: c.id, name: c.name, sort: c.sort })),
      live: catalog.live
    };

    try {
      const res = await fetch(API_BASE + '/api/v1/categories', { headers: { Accept: 'application/json' } });
      const body = await res.json();
      if (body && body.code === 0 && Array.isArray(body.data)) {
        catCache = { list: body.data, live: true };
      }
    } catch (e) {
      /* 保持 mock */
    }

    if (!table.isConnected) return;
    renderCatTable();
    const status = $('#api-status');
    if (status) {
      status.innerHTML = catCache.live
        ? '· 已连接后端接口，以下为数据库中的真实数据'
        : '· 未连接到后端（或接口返回 501），当前展示演示数据';
      status.style.color = catCache.live ? 'var(--brand)' : 'var(--ink-3)';
    }
  }

  function renderCatTable() {
    const table = $('#cat-table');
    if (!table || !catCache) return;
    table.innerHTML = '' +
      '<table class="admin-table">' +
        '<thead><tr><th style="width:70px">ID</th><th>名称</th><th style="width:90px">排序</th><th style="width:70px"></th></tr></thead>' +
        '<tbody>' +
          catCache.list.map((c) =>
            '<tr><td class="num">' + esc(c.id) + '</td><td>' + esc(c.name) + '</td>' +
            '<td class="num">' + esc(c.sort) + '</td>' +
            '<td><div class="row-actions">' +
              '<button class="icon-mini danger" data-action="del-cat" data-id="' + esc(c.id) + '" aria-label="删除">' + icon('i-trash') + '</button>' +
            '</div></td></tr>'
          ).join('') +
        '</tbody>' +
      '</table>' +
      (catCache.live ? '' : '<p style="font-size:11.5px;color:var(--ink-3);margin-top:14px">演示模式下的增删只影响当前页面，刷新即还原。</p>');
  }

  function createCategory(form) {
    const nameEl = form.elements.name;
    const sortEl = form.elements.sort;
    const name = nameEl.value.trim();
    const sort = Number(sortEl.value) || 0;
    const err = nameEl.closest('.field').querySelector('.err');

    if (name.length < 1) {
      nameEl.classList.add('invalid');
      if (err) err.textContent = '请输入分类名称';
      return;
    }
    nameEl.classList.remove('invalid');
    if (err) err.textContent = '';

    const id = catCache.list.reduce((m, c) => Math.max(m, Number(c.id) || 0), 0) + 1;
    catCache.list.push({ id: id, name: name, sort: sort });
    catCache.list.sort((a, b) => (a.sort - b.sort) || (a.id - b.id));
    renderCatTable();
    form.reset();
    toast('分类「' + name + '」已创建（演示）');
  }

  /* ============ 404 ============ */
  function viewNotFound() {
    return '<div class="wrap page">' +
      emptyState('i-search', '页面不存在', '链接可能已失效，或者商品已经下架', '回到首页', '#/') +
      '</div>';
  }

  /* ============ 事件 ============ */
  document.addEventListener('click', (e) => {
    const el = e.target.closest('[data-action]');
    if (!el) return;
    const action = el.dataset.action;
    const id = el.dataset.id;

    if (action === 'refresh-cache-stats') {
      e.preventDefault();
      loadCacheStats();
      return;
    }

    if (action === 'add') {
      e.preventDefault();
      const dq = $('#dq');
      const qty = dq ? (Number(dq.textContent) || 1) : 1;
      addToCart(id, qty);
      return;
    }
    if (action === 'buy') {
      e.preventDefault();
      const qty = Number($('#dq') ? $('#dq').textContent : 1) || 1;
      addToCart(id, qty);
      go('#/checkout');
      return;
    }
    if (action === 'dq-inc' || action === 'dq-dec') {
      const p = byId(parseRoute().seg[1]);
      if (!p) return;
      detailQty = Math.max(1, Math.min(detailQty + (action === 'dq-inc' ? 1 : -1), p.stock));
      const label = $('#dq');
      if (label) label.textContent = detailQty;
      return;
    }
    if (action === 'inc' || action === 'dec') {
      const line = findEntry(id);
      if (!line) return;
      setQty(id, line.qty + (action === 'inc' ? 1 : -1));
      return;
    }
    if (action === 'remove') {
      removeFromCart(id);
      toast('已从购物车移除');
      return;
    }
    if (action === 'logout') {
      clearAuth('已退出登录');
      go('#/');
      return;
    }
    if (action === 'auth-mode') {
      const mode = el.dataset.mode;
      const cur = parseRoute();
      const next = cur.params.get('next');
      go('#/login?mode=' + mode + (next ? '&next=' + encodeURIComponent(next) : ''));
      return;
    }
    if (action === 'mock-pay') {
      payOrder(el.dataset.no, Number(el.dataset.amount) || 0);
      return;
    }
    if (action === 'confirm-order') {
      confirmOrder(el.dataset.no);
      return;
    }
    if (action === 'cancel-order') {
      // 后端只允许待支付的单取消（其余返回 50002），前端不自己判断状态，
      // 让错误提示统一由服务端给，避免两边规则不一致。
      cancelOrder(el.dataset.no);
      return;
    }
    if (action === 'reload-orders') {
      state.orders.loaded = false;
      render();
      return;
    }
    if (action === 'receive-coupon') {
      const input = $('#coupon-id-input');
      const id = input ? Number(input.value.trim()) : 0;
      if (!id || id <= 0) { toast('请填写有效的优惠券 ID'); return; }
      receiveCoupon(id);
      return;
    }
    if (action === 'del-cat') {
      if (!catCache) return;
      catCache.list = catCache.list.filter((c) => String(c.id) !== String(id));
      renderCatTable();
      toast('已删除（演示）');
      return;
    }
  });

  // 键盘可达：快捷按钮支持回车
  document.addEventListener('keydown', (e) => {
    if (e.key !== 'Enter' && e.key !== ' ') return;
    const el = e.target.closest('.pcard-quick');
    if (!el) return;
    e.preventDefault();
    addToCart(el.dataset.id, 1);
  });

  document.addEventListener('submit', (e) => {
    const form = e.target;

    if (form.id === 'search-form') {
      e.preventDefault();
      const q = ($('#search-input').value || '').trim();
      go(q ? '#/list?q=' + encodeURIComponent(q) : '#/list');
      return;
    }
    if (form.id === 'auth-form') {
      e.preventDefault();
      doAuth(form);
      return;
    }
    if (form.id === 'checkout-form') {
      e.preventDefault();
      placeOrder(form);
      return;
    }
    if (form.id === 'cat-form') {
      e.preventDefault();
      createCategory(form);
      return;
    }
  });

  // 结算页选券：更新选中态和金额摘要，不整页 render（避免重新拉可用券/丢失滚动位置）。
  document.addEventListener('change', (e) => {
    if (!e.target.matches('input[name="coupon"]')) return;
    const raw = e.target.value;
    state.selectedCoupon = raw ? Number(raw) : null;
    $$('.coupon-opt').forEach((label) => {
      const input = label.querySelector('input[name="coupon"]');
      label.classList.toggle('selected', !!input && input.checked);
    });
    const summary = $('.summary');
    if (summary && $('#submit-order')) {
      const sub = cartTotal();
      const discount = selectedDiscount();
      const rows = summary.querySelectorAll('.summary-row');
      let discountRow = null;
      rows.forEach((r) => { if (r.hasAttribute('data-coupon-row')) discountRow = r; });
      if (discountRow) {
        discountRow.style.display = discount ? '' : 'none';
        const strong = discountRow.querySelector('strong');
        if (strong) strong.textContent = '-' + yuan(discount);
      }
      const total = summary.querySelector('.summary-total strong');
      if (total) total.textContent = yuan(Math.max(0, sub - discount));
    }
  });

  // 搜索框展开
  $('#search-toggle').addEventListener('click', () => {
    const box = $('#search-form');
    const input = $('#search-input');
    box.classList.toggle('open');
    if (box.classList.contains('open')) input.focus();
    else input.value = '';
  });

  // 输入时的即时提示：手机号字段只留数字
  document.addEventListener('input', (e) => {
    const t = e.target;
    if (t.matches('input[inputmode="numeric"]')) {
      const v = t.value.replace(/\D/g, '');
      if (v !== t.value) t.value = v;
    }
  });

  // 顶栏滚动阴影
  let lastY = 0;
  window.addEventListener('scroll', () => {
    const y = window.scrollY;
    $('#header').classList.toggle('scrolled', y > 8);
    lastY = y;
  }, { passive: true });

  // 路由
  window.addEventListener('hashchange', render);

  /* ============ 启动 ============ */
  // 先把分类和商品拉下来再渲染首页，否则首屏会是空的。
  (async function boot() {
    load();
    syncHeader();
    await loadCatalog();
    await render();
    refreshMe();
  })();
})();
