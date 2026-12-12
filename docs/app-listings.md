# 鸿蒙 App 提交与目录条目（App Listings）

参照一个成熟应用目录的提交流程设计：一页长表单，左侧分区导航带
完成勾选，草稿自动保存，必填分区全部完成后才能发布。平台为
HarmonyOS：分发走官网与应用市场（AppGallery），
系统要求按定价模式与支持设备表达。

实现落在迁移 `00016_app_listings.sql`、sqlc 查询
`internal/db/queries/apps.sql`、领域模型 `internal/model/app.go`、
存储层 `internal/store/apps.go`、API `internal/server/api_apps.go`
和前端 `web/src/pages/app-submit.tsx`。

## 1. 分区一览

| 分区（表单顺序） | 必填 | 内容 |
| --- | --- | --- |
| About the app | ✓ | 名称、标语、描述、开发者 |
| Icon and screenshots | ✓ | 图标、截图（≤10）、演示视频（可选） |
| Where to get it | ✓ | 官网、应用市场（AppGallery）链接 |
| Price and requirements | ✓ | 定价模式、支持设备（可选）、语言（可选）、开源、离线可用 |
| Categories | ✓ | 1 个主分类 + 至多 2 个附加分类 |
| An alternative to | 可选 | 指向目录内其他条目的多对多 |
| Social links | 可选 | X / Bluesky / Threads / Mastodon / Discord / YouTube / GitHub |
| Discount（会员优惠） | 可选 | 优惠文案 + 兑换码 + 可选结束日期 |
| Badge | ✓ | 是否展示徽章、徽章主题（auto/light/dark） |

## 2. 表结构

```mermaid
erDiagram
  users ||--o{ apps : submits
  apps ||--o{ app_screenshots : has
  apps ||--o{ app_category_assignments : has
  app_categories ||--o{ app_category_assignments : includes
  apps ||--o{ app_alternatives : lists
  apps ||--o{ app_alternatives : listed_by
  apps ||--o{ app_social_links : has

  apps {
    integer id PK
    text slug UK "URL 标识，由名称派生，只在创建时生成"
    text name "≤40 字"
    text tagline "≤60 字"
    text description "≤4000 字，发布时 ≥80 字"
    text developer "≤80 字"
    integer submitted_by FK
    text status "draft|pending|published|rejected|archived"
    blob icon "图标字节，仅 PNG，方形 ≥512"
    text video_url
    text website
    text appgallery_url "应用市场链接"
    text pricing "free|freemium|one_time|subscription"
    text languages "JSON 数组"
    text devices "JSON 数组：phone|tablet|pc|wearable|tv|car"
    integer is_open_source
    text github_url
    integer works_offline
    text discount_offer "≤20 字，与 code 成对出现"
    text discount_code "大写字母/数字/连字符"
    text discount_ends_on "YYYY-MM-DD，可空"
    integer badge_enabled
    text badge_theme "auto|light|dark"
    text submitted_at
    text published_at
    text created_at
    text updated_at
  }
  app_screenshots {
    integer id PK
    integer app_id FK
    integer position "1..N，store 重写紧凑"
    blob data "≤10MiB，手机竖屏"
    text mime
    integer width
    integer height
    integer size_bytes
    text created_at
  }
  app_categories {
    integer id PK
    text slug UK
    text name
    text icon "lucide 图标名（kebab）"
    integer sort_order
    integer active
  }
  app_category_assignments {
    integer app_id PK FK
    integer category_id PK FK
    integer is_main "部分唯一索引保证每条目恰一个主分类"
    integer position
  }
  app_alternatives {
    integer app_id PK FK
    integer alternative_app_id PK FK "不能等于自身"
    integer position
  }
  app_social_links {
    integer app_id PK FK
    text platform PK "x|bluesky|threads|mastodon|discord|youtube|github"
    text value "手填的 handle 或 URL，链接拼接由展示层做"
    integer position
  }
```

设计要点：

- **硬限制进数据库的 CHECK，软规则在发布时判断。** 长度上限、枚举、
  优惠成对（`discount_offer` 与 `discount_code` 同空同非空）用 CHECK
  兜底；「描述 ≥80 字」这类规则不进 CHECK，因为草稿允许写一半 ——
  它属于发布门禁（见第 3 节）。
- **图标沿用状态页 logo 的存法**（BLOB 在主行、单独接口上传），
  保存表单不需要拖着图标字节走；截图每个可达 10 MiB 且最多 10 张，
  所以独立成表，列表/编辑只读元数据，字节按需取。
- **支持设备按鸿蒙口径表达**：`devices` 是可选多选的设备类型
  （手机/平板/PC/手表/智慧屏/车载），与 languages 一样用 JSON 列。
- **categories 是参考数据而不是枚举。** 迁移预置通用目录
  （AI Agents、Design & Graphics 等 14 个，含下拉顺序），
  新增分类是插入一行而不是一条迁移。主分类唯一性用
  `WHERE is_main = 1` 的部分唯一索引在数据库层保证。
- **alternatives 双向可查。** 自引用多对多，反方向索引支持
  「哪些条目把我列为替代品」。
- **social_links 按平台一行。** 平台集合在 API 的白名单和
  CHECK 里各写一份（与状态页 analytics 类型的既有做法一致）；
  新增平台改两处校验即可，不用迁移加列。
- **languages/devices 用 JSON 列**，与 monitors.tags 相同的形状：
  有序集合、前端以 chip 编辑。`submitted_by` 指向 users，
  单管理员部署下可空；将来接公开注册时自然成为归属字段。

## 3. 分区完整性与状态流转

```mermaid
stateDiagram-v2
  [*] --> draft
  draft --> pending : submit（完整性门禁）
  pending --> published : publish（完整性门禁）
  draft --> published : publish（完整性门禁）
  pending --> rejected
  published --> archived
  published --> draft : 退回编辑
```

完整性规则（服务端 `model.AppListing.SectionComplete` 与前端
`appSectionStatus` 同一份规则，改规则改两处并同步测试）：

| 分区 | 完成条件 |
| --- | --- |
| about | name、tagline、developer 非空，描述 ≥ 80 字（按字符计，非字节） |
| media | 图标存在且截图 ≥ 1 |
| distribution | website 非空 |
| pricing | pricing 非空（devices、languages 可选） |
| categories | 1–3 个分类，恰一个主分类 |
| badge | badge_theme 是 auto/light/dark 之一（创建时默认 auto，故默认完成） |
| alternatives / social / deal | 始终完成（可选，不阻塞） |

发布/提交接口在不完整时返回 `422` 并在错误信息里列出未完成的分区名，
表单的 Publish 按钮则在浏览器端预先禁用并给出同样一份清单。

## 4. 表单设计

`web/src/pages/app-submit.tsx`，路由 `#/apps`（列表）→
`#/apps/{id}`（表单），新建态为 `#/apps/0`。

- **布局与导航**：单列长页面，左侧粘性分区导航（桌面端），
  每项带状态标记——绿色对勾 = 必填且完成、空心圈 = 必填未完成、
  灰点 = 可选。点击平滑滚动到分区，滚动时高亮当前分区；
  移动端收为顶部横向滚动的分区条。
- **自动保存**：键入后 900 ms 防抖 PUT 整份文档（与状态页编辑器
  同一策略：「整份文档一次保存」，分类/替代品的顺序即数组顺序）。
  保存响应不覆盖正在输入的内容（发出时的快照与当前表单一致才算
  干净）。新建态在填入名称前不建行，首次保存或首次上传媒体时
  创建草稿并把 URL 替换为真实 id（replaceState，不污染返回栈）。
  slug 在创建时由 server 从名称派生（`Aurora Notes 2.0!` →
  `aurora-notes-2-0`，冲突自动加 `-2`、`-3`），之后不随改名变化。
- **控件映射**：
  - 名称/标语/描述右上角实时计数 `n of max`；描述下方常驻
    「At least 80 characters」提示；
  - 定价模式用胶囊分段选择器，文案随定价动态变化
    （Free to use, with paid features...）；
  - 支持设备是可选的开关 chip 行（手机/平板/PC/手表/智慧屏/车载），
    语言复用现成的 `TagsField` chip 编辑器；
  - 开源/离线用灰底开关行，开启「开源」才露出
    GitHub 仓库输入；
  - 分类是 chip 行：主分类带蓝色 `Main` 徽标，其余显示
    `Make main`，末尾是带搜索图标的下拉（至多 3 个）；
  - 替代品是先 chip 后搜索框：输入后防抖请求
    `GET /api/v1/apps/search`，结果行点选加入，结果带名称与 slug；
  - 社交链接是双列固定字段格，placeholder 照抄示例格式；
  - 优惠的 offer/code 并排，code 输入自动大写，结束日期用原生
    date 输入，空 = 无结束日期；
  - 徽章分区有实时预览 pill 和可复制的 HTML / Markdown 片段；
  - 图标与截图上传都用文件输入，截图格带「First」角标、
    前后移动与删除按钮，第一张即页面首图。
- **媒体约束**：图标在服务端强制 PNG、正方形、≥512×512、
  ≤10 MiB（尺寸由服务端解码 PNG 头得到，不信任文件名）；截图只校验
  PNG/JPEG 格式与单张 ≤10 MiB、每条目 ≤10 张，不限制尺寸与比例，
  宽高仅作为元数据存下供展示。
- **预览**：头部 Preview 打开模态框，按前台条目页的骨架渲染
  当前草稿（图标、定价/设备 chip 行、获取按钮、首图+截图墙、
  描述分段、分类、会员优惠横幅——优惠横幅走与服务端相同的
  「成对且未过结束日期」判断）。
- **发布**：Publish 按钮在六个必填分区齐备前禁用（title 列出
  缺失项），点击后先确保草稿已保存再发布；服务端再校验一次，
  状态变 `published` 并记 `published_at`（重复发布保留首次
  `submitted_at`）。
- **删除**：编辑页左侧导航下有 Delete listing，列表页行菜单同理，
  都走统一确认框，连同全部媒体级联删除。

文案目前是页面内的英文常量。控制台其余页面走 i18n key；
待表单稳定后再把这批字符串收进词典（需同步十个语言文件）。

## 5. API 一览

全部走既有 authenticated 包装（会话或 API token）：

| 方法与路径 | 用途 |
| --- | --- |
| `GET /api/v1/apps` | 条目列表（无图标字节，`hasIcon` 标记在） |
| `POST /api/v1/apps` | 建草稿（名称可暂缺，slug 自动派生） |
| `GET /api/v1/apps/{id}` | 条目全量（含媒体元数据与分区完整性） |
| `PUT /api/v1/apps/{id}` | 保存整份文档（媒体与状态不动） |
| `DELETE /api/v1/apps/{id}` | 删除条目（级联） |
| `POST /api/v1/apps/{id}/submit` | 提交待审（门禁同发布） |
| `POST /api/v1/apps/{id}/publish` | 发布（门禁见第 3 节） |
| `GET/POST/DELETE /api/v1/apps/{id}/icon` | 图标读取/上传/清除 |
| `POST /api/v1/apps/{id}/screenshots` | 追加截图到末尾 |
| `GET .../screenshots/{screenshotId}` | 截图字节 |
| `DELETE .../screenshots/{screenshotId}` | 删除并紧凑位置 |
| `POST .../screenshots/order` `{ids:[...]}` | 重排，必须恰好列全 |
| `GET /api/v1/app-categories` | 分类目录（表单下拉） |
| `GET /api/v1/apps/search?q=&excludeId=` | 替代品搜索（≤20 条） |

视图里每条目都带 `sections`（九个分区各自的完整性）与
`canPublish`，列表页据此显示 `n/6 sections`。

## 6. 验证与后续

已有测试：`internal/store/apps_test.go`（往返、媒体位置紧凑与重排、
分区规则、优惠有效期、多字节描述按字符计）、
`internal/server/api_apps_test.go`（slug 派生与冲突、十余种校验拒绝、
发布门禁 422、图标/截图规格拒绝、替代品不能指向自身）、
`web/src/test/app-listing.test.ts`（前端同规则复刻）。

待办（不在本次范围）：

- 公共条目页 `/apps/{slug}`（服务端渲染、含徽章图片接口
  `/apps/{slug}/badge.svg`，与表单里的片段生成对应）；
- 待审队列与驳回理由（状态机已留 `pending`/`rejected`）；
- 开源条目的 GitHub stars 抓取与缓存；
- 分类目录的管理界面（现在只能靠迁移预置或直接写库）；
- 表单文案 i18n 化；
- 公开提交（匿名注册）——`submitted_by` 已就位。
