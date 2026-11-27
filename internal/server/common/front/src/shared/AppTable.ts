import { cloneVNode, defineComponent, Fragment, h, type PropType, type VNode } from 'vue';
import { ElEmpty, ElTable, ElTableColumn } from 'element-plus';
import { useI18n } from '@shared/i18n';

export function tableColumns(nodes: VNode[], fixFirstColumn: boolean): VNode[] {
  let first = true;
  function visit(node: VNode): VNode {
    if (node.type === Fragment && Array.isArray(node.children)) {
      const copy = cloneVNode(node);
      copy.children = (node.children as VNode[]).map(visit);
      return copy;
    }
    if (node.type !== ElTableColumn || !first) return node;
    first = false;
    return node.props?.fixed !== undefined ? node : cloneVNode(node, { fixed: fixFirstColumn ? 'left' : false });
  }
  return nodes.map(visit);
}

export default defineComponent({
  name: 'AppTable',
  inheritAttrs: false,
  props: {
    data: { type: Array as PropType<object[]>, default: () => [] },
    fixFirstColumn: { type: Boolean, default: true },
  },
  setup(props, { attrs, slots }) {
    const { t } = useI18n();
    return () => props.data.length === 0
      ? h('div', { class: ['app-table-empty', attrs.class] }, slots.empty?.() || h(ElEmpty, { description: String(attrs['empty-text'] || t("No data")), imageSize: 48 }))
      : h(ElTable, { fit: true, ...attrs, data: props.data, class: ['app-table', attrs.class] }, {
      ...slots,
      default: () => tableColumns(slots.default?.() || [], props.fixFirstColumn && props.data.length > 0),
    });
  },
});
