/**
 * 演示数据（mock）
 *
 * 字段与后端 model 保持一致：
 *   price_cents  单位是「分」，整数，永远不要用浮点存价格
 *   status       1 = 在售，0 = 下架
 *   cat          仅前端使用，对应分类 slug
 *
 * 后端商品接口实现后，把 MALL.api.useMock 改成 false 即可切换真实数据。
 */
const MALL = {};

MALL.categories = [
  { id: 1, slug: 'digital',    name: '数码周边', desc: '克制的好设计', icon: 'i-headphones' },
  { id: 2, slug: 'home',       name: '家居生活', desc: '让日常更顺手', icon: 'i-mug' },
  { id: 3, slug: 'coffee',     name: '咖啡茶饮', desc: '一杯手作时间', icon: 'i-kettle' },
  { id: 4, slug: 'stationery', name: '文具手作', desc: '写下来才算数', icon: 'i-pen' }
];

MALL.products = [
  {
    id: 101, cat: 'digital', icon: 'i-headphones',
    name: '静界 Pro 头戴降噪耳机',
    subtitle: '38dB 主动降噪 · 60 小时续航',
    price_cents: 89900, original_cents: 109900,
    stock: 42, sales: 326, rating: 4.9, reviews: 128,
    tag: '编辑推荐',
    desc: '把地铁的轰鸣关在耳罩之外。双馈麦克风每秒采样 48000 次，降噪深度 38dB；单次充电可用 60 小时，通勤两周不用找线。蛋白皮耳罩可拆洗，长时间佩戴不闷耳。',
    specs: [['单元', '40mm 动圈'], ['降噪', '38dB 双馈 ANC'], ['续航', '60h（关降噪）'], ['重量', '248g']]
  },
  {
    id: 102, cat: 'digital', icon: 'i-speaker',
    name: '方寸便携蓝牙音箱',
    subtitle: '掌心大小 · IPX7 防水',
    price_cents: 45900, original_cents: null,
    stock: 88, sales: 512, rating: 4.7, reviews: 203,
    tag: '',
    desc: '机身只有一罐可乐那么大，声音却不含糊。被动辐射器带来扎实低频，IPX7 泡水半小时无碍，露营、浴室、厨房随便放。',
    specs: [['功率', '10W'], ['防水', 'IPX7'], ['续航', '18h'], ['连接', 'BT 5.3']]
  },
  {
    id: 103, cat: 'digital', icon: 'i-laptop',
    name: '铝合金折叠笔记本支架',
    subtitle: '六档调节 · 全铝 CNC',
    price_cents: 12900, original_cents: 15900,
    stock: 150, sales: 890, rating: 4.8, reviews: 441,
    tag: '热卖',
    desc: '把屏幕抬到视线高度，颈椎会谢谢你。整块 6063 铝 CNC 铣出来，六档角度，合起来只有 1.4cm 厚，塞进电脑包不占地方。',
    specs: [['材质', '6063 铝合金'], ['角度', '6 档'], ['承重', '10kg'], ['折叠厚度', '14mm']]
  },
  {
    id: 104, cat: 'digital', icon: 'i-charger',
    name: '桌面无线充电座',
    subtitle: '磁吸对准 · 15W 快充',
    price_cents: 19900, original_cents: null,
    stock: 76, sales: 268, rating: 4.6, reviews: 96,
    tag: '',
    desc: '手机放上去就自动吸正，不用摸黑找线圈。15W 快充带温控，底座是整块胡桃木，放在桌上像件小家具。',
    specs: [['功率', '15W Max'], ['接口', 'USB-C'], ['底座', '胡桃木'], ['兼容', 'Qi2']]
  },
  {
    id: 201, cat: 'home', icon: 'i-mug',
    name: '手作陶土马克杯',
    subtitle: '柴烧釉面 · 每只都不一样',
    price_cents: 8800, original_cents: null,
    stock: 60, sales: 745, rating: 4.9, reviews: 312,
    tag: '手作',
    desc: '拉坯成型，柴窑烧制，釉色会随火路流动，所以每只杯子的纹理都是独一份。杯壁厚 5mm，握着有分量，热茶降温也慢。容量 320ml。',
    specs: [['容量', '320ml'], ['工艺', '柴烧'], ['材质', '高白泥'], ['可机洗', '是']]
  },
  {
    id: 202, cat: 'home', icon: 'i-pillow',
    name: '水洗亚麻抱枕套',
    subtitle: '石洗工艺 · 越洗越软',
    price_cents: 11900, original_cents: 14900,
    stock: 120, sales: 403, rating: 4.7, reviews: 158,
    tag: '',
    desc: '100% 亚麻，经过石洗预处理，第一天上手就没有硬挺感。隐形拉链，45×45cm 标准内芯尺寸，换季直接丢进洗衣机。',
    specs: [['尺寸', '45×45cm'], ['材质', '100% 亚麻'], ['工艺', '石洗'], ['拉链', '隐形']]
  },
  {
    id: 203, cat: 'home', icon: 'i-candle',
    name: '雪松香薰蜡烛',
    subtitle: '大豆蜡 · 燃烧 45 小时',
    price_cents: 15900, original_cents: null,
    stock: 35, sales: 219, rating: 4.8, reviews: 87,
    tag: '限量',
    desc: '前调是雪松与佛手柑，中调带一点皮革和烟草，尾调落在琥珀上。100% 大豆蜡，无黑烟，玻璃杯烧完洗净可以当笔筒。',
    specs: [['净含量', '220g'], ['燃烧时长', '45h'], ['蜡基', '大豆蜡'], ['香调', '木质调']]
  },
  {
    id: 204, cat: 'home', icon: 'i-tray',
    name: '极简实木收纳托盘',
    subtitle: '黑胡桃木 · 手工打磨',
    price_cents: 9800, original_cents: null,
    stock: 92, sales: 176, rating: 4.6, reviews: 64,
    tag: '',
    desc: '玄关放钥匙、书桌放笔、床头放表，一块托盘解决小物散落。黑胡桃整木开料，榫卯拼接，边角全部手工倒圆。',
    specs: [['尺寸', '24×16×2cm'], ['材质', '黑胡桃'], ['表面', '木蜡油'], ['工艺', '榫卯']]
  },
  {
    id: 301, cat: 'coffee', icon: 'i-kettle',
    name: '手冲咖啡壶套装',
    subtitle: '细口壶 + 滤杯 + 分享壶',
    price_cents: 32900, original_cents: 39900,
    stock: 28, sales: 154, rating: 4.8, reviews: 72,
    tag: '套装优惠',
    desc: '一套够用的手冲入门装备：600ml 细口壶控水稳定，锥形滤杯配 40 张滤纸，600ml 玻璃分享壶带刻度。不用再一件件凑。',
    specs: [['壶容量', '600ml'], ['滤杯', 'V60 锥形'], ['分享壶', '600ml'], ['附赠', '滤纸 40 张']]
  },
  {
    id: 302, cat: 'coffee', icon: 'i-beans',
    name: '耶加雪菲 日晒咖啡豆',
    subtitle: '浅烘 · 柑橘与花香',
    price_cents: 9800, original_cents: null,
    stock: 200, sales: 634, rating: 4.9, reviews: 289,
    tag: '新鲜烘焙',
    desc: '埃塞俄比亚耶加雪菲产区，日晒处理，浅烘。磨开是明显的柑橘和茉莉，入口像红茶，尾段回甘干净。下单后 48 小时内烘焙发货。',
    specs: [['产地', '埃塞俄比亚'], ['处理法', '日晒'], ['烘焙度', '浅烘'], ['规格', '250g']]
  },
  {
    id: 303, cat: 'coffee', icon: 'i-bottle',
    name: '冷萃玻璃瓶',
    subtitle: '内置滤网 · 冷泡 12 小时',
    price_cents: 13900, original_cents: null,
    stock: 64, sales: 241, rating: 4.7, reviews: 103,
    tag: '',
    desc: '睡前放两勺粉、加满冷水，冰箱放一夜，早上就是一杯低酸冷萃。高硼硅玻璃耐冷热温差，滤网可拆洗。',
    specs: [['容量', '750ml'], ['材质', '高硼硅玻璃'], ['滤网', '304 不锈钢'], ['耐温差', '-20~120℃']]
  },
  {
    id: 304, cat: 'coffee', icon: 'i-teapot',
    name: '白瓷茶具两件套',
    subtitle: '壶 + 两只杯 · 手绘描边',
    price_cents: 22800, original_cents: 26800,
    stock: 19, sales: 88, rating: 4.8, reviews: 41,
    tag: '',
    desc: '德化白瓷，胎薄透光，壶口有细密滤孔，出汤不用另配滤网。描金边手工绘制，配两只 60ml 品杯，适合一个人喝到两个人。',
    specs: [['壶容量', '220ml'], ['杯容量', '60ml'], ['材质', '德化白瓷'], ['工艺', '手绘描金']]
  },
  {
    id: 401, cat: 'stationery', icon: 'i-bookmark',
    name: '黄铜蚀刻书签',
    subtitle: '会氧化的金属 · 越用越有味道',
    price_cents: 4500, original_cents: null,
    stock: 300, sales: 1120, rating: 4.6, reviews: 387,
    tag: '',
    desc: '0.5mm 黄铜片蚀刻成型，表面不做防氧化涂层，用得久了会自然生出温润的包浆。附赠棉麻小袋。',
    specs: [['材质', 'H62 黄铜'], ['厚度', '0.5mm'], ['尺寸', '12×3cm'], ['包装', '棉麻袋']]
  },
  {
    id: 402, cat: 'stationery', icon: 'i-notebook',
    name: '牛皮纸方格笔记本',
    subtitle: '100g 道林纸 · 平摊装订',
    price_cents: 3900, original_cents: null,
    stock: 480, sales: 2033, rating: 4.7, reviews: 622,
    tag: '囤货款',
    desc: '100g 米白道林纸，钢笔写不透。裸脊锁线装订，能 180° 平摊，写到最后几页也不硌手。5mm 方格，A5 大小。',
    specs: [['开本', 'A5'], ['内页', '100g 道林纸'], ['页数', '160'], ['装订', '裸脊锁线']]
  },
  {
    id: 403, cat: 'stationery', icon: 'i-pen',
    name: '黄铜杆钢笔',
    subtitle: 'F 尖 · 越写越顺手',
    price_cents: 25900, original_cents: 29900,
    stock: 46, sales: 137, rating: 4.8, reviews: 58,
    tag: '',
    desc: '整支黄铜车削，重心略靠前，长时间书写不累。德国进口 F 尖，出墨节制，配活塞上墨器，可用墨水瓶也可换墨囊。',
    specs: [['笔尖', 'F（0.5mm）'], ['笔杆', 'H62 黄铜'], ['上墨', '活塞 / 墨囊'], ['重量', '38g']]
  },
  {
    id: 404, cat: 'stationery', icon: 'i-box',
    name: '桌面收纳木盒',
    subtitle: '三格分区 · 可叠放',
    price_cents: 16900, original_cents: null,
    stock: 58, sales: 205, rating: 4.5, reviews: 73,
    tag: '',
    desc: '三格分区，笔、便签、数据线各归各位。盒沿做了 2mm 倒角，叠两只也稳。橡木本色，木蜡油处理。',
    specs: [['尺寸', '28×18×7cm'], ['材质', '橡木'], ['分区', '3 格'], ['表面', '木蜡油']]
  }
];

MALL.services = [
  { icon: 'i-truck',  title: '满 199 顺丰包邮', desc: '工作日 16:00 前下单当日发出' },
  { icon: 'i-shield', title: '正品保障',        desc: '官方渠道直供，支持验真' },
  { icon: 'i-return', title: '7 天无理由',      desc: '不影响二次销售即可退换' }
];

MALL.reviews = [
  { user: '林**', rating: 5, date: '2026-10-28', text: '包装很用心，实物比图片还好看，送人自用都合适。' },
  { user: '陈**', rating: 5, date: '2026-10-21', text: '用了两周，做工扎实，细节处理得很干净，值得这个价。' },
  { user: '王**', rating: 4, date: '2026-10-14', text: '整体满意，发货也快，就是颜色比页面显示的略深一点。' }
];

MALL.banners = [
  { kicker: 'AUTUMN / 2026', title: '把日子过得\n慢一点', text: '新一季的桌面与厨房选物，从一只杯子开始。', cta: '看看新品', href: '#/list' }
];
