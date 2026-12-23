<template>
    <ErrorPage :code="401" :title="$t('layout.noAccess.title')" :action-text="$t('layout.noAccess.loginAgain')" @action="onSetAuth">
        <template #image>
            <img src="@/assets/image/401.svg" alt="" />
        </template>
    </ErrorPage>
</template>

<script lang="ts">
import { useRouter, useRoute } from 'vue-router';
import { clearSession } from '@/common/utils/storage';
import { URL_LOGIN } from '@/router/staticRouter';
import ErrorPage from './ErrorPage.vue';

export default {
    name: '401',
    components: { ErrorPage },
    setup() {
        const router = useRouter();
        const route = useRoute();

        const onSetAuth = () => {
            clearSession();
            router.push({ path: URL_LOGIN, query: route.query });
        };

        return {
            onSetAuth,
        };
    },
};
</script>
