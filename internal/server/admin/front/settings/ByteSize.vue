<script setup lang="ts">
import {ref,watch} from 'vue';
import {ElInput,ElSelect,ElOption} from 'element-plus';
import {uiText} from '@shared/uiText';
import {bytes,amount,units} from './bytes';
const props=defineProps<{value?:number|null;label:string;placeholder:string}>();
const emit=defineEmits<{change:[value:number|undefined]}>();
const unit=ref(1024),text=ref('');
watch(()=>props.value,n=>{
  if(Number.isNaN(n)||bytes(text.value,unit.value)===n)return;
  unit.value=units.find(u=>n&&n>=u.scale)?.scale??1024;
  text.value=n==null?'':amount(n,unit.value);
},{immediate:true});
function update(value:string){text.value=value;emit('change',bytes(value,unit.value))}
</script>
<template>
  <div class="byte-size">
    <ElInput :aria-label="label" :model-value="text" :placeholder="placeholder" inputmode="decimal" @input="update"/>
    <ElSelect v-model="unit" :aria-label="uiText('Unit')" @change="update(text)">
      <ElOption v-for="u in units" :key="u.scale" :label="uiText(u.name)" :value="u.scale"/>
    </ElSelect>
  </div>
</template>
<style scoped>
.byte-size{display:grid;grid-template-columns:minmax(0,1fr) 100px;gap:8px;width:100%}
</style>
