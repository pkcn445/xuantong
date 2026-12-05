/**
 * Element Plus 图标注册表。
 *
 * 控制台从 Element UI 迁移过来，模板里既有 `<el-icon><Refresh /></el-icon>` 这种
 * 组件写法，也有 `icon="el-icon-refresh"` 这种字符串属性（Element Plus 的
 * `icon` / `prefix-icon` 属性接受字符串并走动态组件解析）。
 *
 * 这里把用到的图标同时注册成两种名字：
 * - PascalCase（`Refresh`），供模板里的 `<Refresh />` 使用；
 * - 旧类名（`el-icon-refresh`），让字符串图标属性零改动继续工作。
 *
 * 只注册实际用到的图标，避免把整个图标包打进产物。
 */
import {
  ArrowDown,
  Back,
  Check,
  CircleCheck,
  CircleClose,
  Close,
  Connection,
  Cpu,
  DataAnalysis,
  DataLine,
  Delete,
  Document,
  DocumentCopy,
  Download,
  Edit,
  Expand,
  Finished,
  Fold,
  Folder,
  FolderAdd,
  FolderOpened,
  FullScreen,
  Grid,
  Headset,
  InfoFilled,
  Key,
  Link,
  List,
  Loading,
  Lock,
  MagicStick,
  Menu,
  Monitor,
  Operation,
  Plus,
  Promotion,
  Refresh,
  RefreshLeft,
  RefreshRight,
  Search,
  Setting,
  Share,
  SwitchButton,
  Tickets,
  Timer,
  Top,
  TrendCharts,
  Upload,
  UploadFilled,
  User,
  UserFilled,
  VideoPlay,
  Warning,
  WarningFilled
} from '@element-plus/icons-vue'

/** PascalCase 图标名 → 组件。 */
export const icons = {
  ArrowDown,
  Back,
  Check,
  CircleCheck,
  CircleClose,
  Close,
  Connection,
  Cpu,
  DataAnalysis,
  DataLine,
  Delete,
  Document,
  DocumentCopy,
  Download,
  Edit,
  Expand,
  Finished,
  Fold,
  Folder,
  FolderAdd,
  FolderOpened,
  FullScreen,
  Grid,
  Headset,
  InfoFilled,
  Key,
  Link,
  List,
  Loading,
  Lock,
  MagicStick,
  Menu,
  Monitor,
  Operation,
  Plus,
  Promotion,
  Refresh,
  RefreshLeft,
  RefreshRight,
  Search,
  Setting,
  Share,
  SwitchButton,
  Tickets,
  Timer,
  Top,
  TrendCharts,
  Upload,
  UploadFilled,
  User,
  UserFilled,
  VideoPlay,
  Warning,
  WarningFilled
}

/** 旧 Element UI 图标类名（去掉 `el-icon-` 前缀）→ PascalCase 图标名。 */
export const legacyIconNames = {
  'arrow-down': 'ArrowDown',
  back: 'Back',
  check: 'Check',
  'circle-check': 'CircleCheck',
  'circle-close': 'CircleClose',
  close: 'Close',
  connection: 'Connection',
  cpu: 'Cpu',
  'data-analysis': 'DataAnalysis',
  'data-line': 'DataLine',
  copy: 'DocumentCopy',
  delete: 'Delete',
  document: 'Document',
  'document-copy': 'DocumentCopy',
  download: 'Download',
  edit: 'Edit',
  'full-screen': 'FullScreen',
  's-grid': 'Grid',
  headset: 'Headset',
  info: 'InfoFilled',
  key: 'Key',
  link: 'Link',
  loading: 'Loading',
  lock: 'Lock',
  'magic-stick': 'MagicStick',
  menu: 'Menu',
  monitor: 'Monitor',
  's-platform': 'Monitor',
  's-operation': 'Operation',
  plus: 'Plus',
  promotion: 'Promotion',
  refresh: 'Refresh',
  'refresh-left': 'RefreshLeft',
  'refresh-right': 'RefreshRight',
  search: 'Search',
  setting: 'Setting',
  share: 'Share',
  's-unfold': 'Expand',
  's-fold': 'Fold',
  'switch-button': 'SwitchButton',
  timer: 'Timer',
  tickets: 'Tickets',
  top: 'Top',
  'trend-charts': 'TrendCharts',
  upload: 'Upload',
  upload2: 'UploadFilled',
  user: 'User',
  'user-solid': 'UserFilled',
  'video-play': 'VideoPlay',
  warning: 'WarningFilled',
  'warning-outline': 'Warning',
  folder: 'Folder',
  'folder-add': 'FolderAdd',
  'folder-opened': 'FolderOpened',
  list: 'List',
  's-check': 'Finished'
}

/**
 * 注册图标到应用。
 *
 * @param {import('vue').App} app Vue 应用实例
 */
export function installIcons(app) {
  Object.entries(icons).forEach(([name, component]) => {
    app.component(name, component)
  })
  Object.entries(legacyIconNames).forEach(([legacy, name]) => {
    const component = icons[name]
    if (component) app.component(`el-icon-${legacy}`, component)
  })
}
