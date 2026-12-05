/**
 * 视口断点混入。
 *
 * 断点由 Layout 统一监听 resize 后写入 Vuex，页面只读不重复注册监听：
 * - isMobile：< 992px，侧栏抽屉、次要表格列收起、卡片化布局
 * - isTablet：< 1280px，表格收起次级信息列
 */
export default {
  computed: {
    isMobile() {
      return this.$store.state.mobile
    },
    isTablet() {
      return this.$store.state.tablet
    },
    /**
     * 表格重建键。
     *
     * 断点变化时 el-table 的列会动态增删，Element UI 2.x 对动态列支持不完整，
     * 仅调 doLayout() 仍会出现“列头与单元格错位”。把 :key 绑到断点组合上，
     * 跨断点时整张表重新挂载，列注册顺序与渲染保持一致。
     */
    tableKey() {
      return (this.isMobile ? 'm' : 'd') + (this.isTablet ? 't' : 'd')
    }
  }
}
