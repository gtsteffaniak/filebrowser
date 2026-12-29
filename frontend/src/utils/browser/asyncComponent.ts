/** biome-ignore-all lint/correctness/noUnresolvedImports: false positives */
import { type AsyncComponentLoader, type Component, defineAsyncComponent } from 'vue';
import LoadingSpinner from '@/components/ui/feedback/LoadingSpinner.vue';
import LoadFailed from '@/components/ui/feedback/LoadFailed.vue';

export function createAsyncComponent(loader: AsyncComponentLoader<Component>, timeout = 15000): Component {
  return defineAsyncComponent({
    loader,
    loadingComponent: LoadingSpinner,
    errorComponent: LoadFailed,
    timeout,
  });
}
