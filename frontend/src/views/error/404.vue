<template>
    <ErrorPage
        :code="404"
        :title="$t('layout.notFound.title')"
        :msg="$t('layout.notFound.msg')"
        :action-text="$t('layout.notFound.backHomepage')"
        @action="onGoHome"
    >
        <template #image>
            <img src="@/assets/image/404.svg" alt="" />
        </template>
    </ErrorPage>
</template>

<script lang="ts">
import { useRouter } from 'vue-router';
import ErrorPage from './ErrorPage.vue';

export default {
    name: '404',
    components: { ErrorPage },
    setup() {
        const router = useRouter();
        const onGoHome = () => {
            router.push('/');
        };
        return {
            onGoHome,
        };
    },
};
</script>
