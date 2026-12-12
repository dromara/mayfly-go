<template>
    <div class="layout-breadcrumb-seting">
        <el-drawer :title="$t('layout.config.configTitle')" v-model="themeConfig.isDrawer" direction="rtl" destroy-on-close size="320px" @close="onDrawerClose">
            <el-scrollbar class="layout-breadcrumb-seting-bar h-full">
                <!-- ssh终端主题 -->
                <el-divider content-position="left">{{ $t('layout.config.terminalTheme') }}</el-divider>
                <div class="layout-breadcrumb-seting-bar-flex">
                    <div class="layout-breadcrumb-seting-bar-flex-label">{{ $t('layout.config.theme') }}</div>
                    <div class="layout-breadcrumb-seting-bar-flex-value">
                        <el-select v-model="themeConfig.terminalTheme" size="small" style="width: 140px">
                            <el-option v-for="(_, k) in themes" :key="k" :label="k" :value="k"> </el-option>
                            <el-option :label="$t('layout.config.custom')" value="custom"> </el-option>
                        </el-select>
                    </div>
                </div>
                <template v-if="themeConfig.terminalTheme == 'custom'">
                    <div class="layout-breadcrumb-seting-bar-flex mt-2!">
                        <div class="layout-breadcrumb-seting-bar-flex-label">{{ $t('layout.config.fontColor') }}</div>
                        <div class="layout-breadcrumb-seting-bar-flex-value">
                            <el-color-picker v-model="themeConfig.terminalForeground" size="small" @change="onColorPickerChange('terminalForeground')">
                            </el-color-picker>
                        </div>
                    </div>
                    <div class="layout-breadcrumb-seting-bar-flex">
                        <div class="layout-breadcrumb-seting-bar-flex-label">{{ $t('layout.config.backgroundColor') }}</div>
                        <div class="layout-breadcrumb-seting-bar-flex-value">
                            <el-color-picker v-model="themeConfig.terminalBackground" size="small" @change="onColorPickerChange('terminalBackground')">
                            </el-color-picker>
                        </div>
                    </div>
                    <div class="layout-breadcrumb-seting-bar-flex">
                        <div class="layout-breadcrumb-seting-bar-flex-label">{{ $t('layout.config.cursorColor') }}</div>
                        <div class="layout-breadcrumb-seting-bar-flex-value">
                            <el-color-picker v-model="themeConfig.terminalCursor" size="small" @change="onColorPickerChange('terminalCursor')">
                            </el-color-picker>
                        </div>
                    </div>
                </template>

                <div class="layout-breadcrumb-seting-bar-flex mt-2!">
                    <div class="layout-breadcrumb-seting-bar-flex-label">{{ $t('layout.config.fontSize') }}</div>
                    <div class="layout-breadcrumb-seting-bar-flex-value">
                        <el-input-number v-model="themeConfig.terminalFontSize" controls-position="right" :min="12" :max="24" size="small" style="width: 90px">
                        </el-input-number>
                    </div>
                </div>
                <div class="layout-breadcrumb-seting-bar-flex mt-2!">
                    <div class="layout-breadcrumb-seting-bar-flex-label">{{ $t('layout.config.fontWeight') }}</div>
                    <div class="layout-breadcrumb-seting-bar-flex-value">
                        <el-select v-model="themeConfig.terminalFontWeight" size="small" style="width: 90px">
                            <el-option label="normal" value="normal"> </el-option>
                            <el-option label="bold" value="bold"> </el-option>
                        </el-select>
                    </div>
                </div>
                <div class="layout-breadcrumb-seting-bar-flex mt-2!">
                    <div class="layout-breadcrumb-seting-bar-flex-label">{{ $t('layout.config.terminalCharset') }}</div>
                    <div class="layout-breadcrumb-seting-bar-flex-value">
                        <el-select v-model="themeConfig.terminalCharset" size="small" style="width: 140px">
                            <el-option v-for="option in TerminalCharsetOptions" :key="option.value" :label="option.label" :value="option.value" />
                        </el-select>
                    </div>
                </div>
                <div class="mb-3 mt-1 text-xs text-[var(--el-text-color-secondary)]">{{ $t('layout.config.terminalCharsetTip') }}</div>

                <el-divider content-position="left">{{ $t('layout.config.editorSetting') }}</el-divider>
                <div class="layout-breadcrumb-seting-bar-flex">
                    <div class="layout-breadcrumb-seting-bar-flex-label">{{ $t('layout.config.theme') }}</div>
                    <div class="layout-breadcrumb-seting-bar-flex-value">
                        <el-select v-model="themeConfig.editorTheme" size="small" style="width: 130px">
                            <el-option label="vs" value="vs"> </el-option>
                            <el-option label="vs-dark" value="vs-dark"> </el-option>
                            <el-option label="SolarizedLight" value="SolarizedLight"> </el-option>
                            <el-option label="SolarizedDark" value="SolarizedDark"> </el-option>
                        </el-select>
                    </div>
                </div>

                <!-- 全局设置 -->
                <el-divider content-position="left">{{ $t('layout.config.globalSetting') }}</el-divider>
                <div class="layout-breadcrumb-seting-bar-flex mt-3.5!">
                    <div class="layout-breadcrumb-seting-bar-flex-label">{{ $t('layout.config.pagesize') }}</div>
                    <div class="layout-breadcrumb-seting-bar-flex-value">
                        <el-input-number
                            v-model="themeConfig.defaultListPageSize"
                            controls-position="right"
                            :min="10"
                            :max="50"
                            size="small"
                            style="width: 90px"
                        >
                        </el-input-number>
                    </div>
                </div>

                <!-- 全局主题 -->
                <el-divider content-position="left">{{ $t('layout.config.globalTheme') }}</el-divider>
                <div class="layout-breadcrumb-seting-bar-flex">
                    <div class="layout-breadcrumb-seting-bar-flex-label">primary</div>
                    <div class="layout-breadcrumb-seting-bar-flex-value">
                        <el-color-picker v-model="themeConfig.primary" size="small" @change="onColorPickerChange('primary')"> </el-color-picker>
                    </div>
                </div>
                <div class="layout-breadcrumb-seting-bar-flex">
                    <div class="layout-breadcrumb-seting-bar-flex-label">success</div>
                    <div class="layout-breadcrumb-seting-bar-flex-value">
                        <el-color-picker v-model="themeConfig.success" size="small" @change="onColorPickerChange('success')"> </el-color-picker>
                    </div>
                </div>
                <div class="layout-breadcrumb-seting-bar-flex">
                    <div class="layout-breadcrumb-seting-bar-flex-label">info</div>
                    <div class="layout-breadcrumb-seting-bar-flex-value">
                        <el-color-picker v-model="themeConfig.info" size="small" @change="onColorPickerChange('info')"> </el-color-picker>
                    </div>
                </div>
                <div class="layout-breadcrumb-seting-bar-flex">
                    <div class="layout-breadcrumb-seting-bar-flex-label">warning</div>
                    <div class="layout-breadcrumb-seting-bar-flex-value">
                        <el-color-picker v-model="themeConfig.warning" size="small" @change="onColorPickerChange('warning')"> </el-color-picker>
                    </div>
                </div>
                <div class="layout-breadcrumb-seting-bar-flex">
                    <div class="layout-breadcrumb-seting-bar-flex-label">danger</div>
                    <div class="layout-breadcrumb-seting-bar-flex-value">
                        <el-color-picker v-model="themeConfig.danger" size="small" @change="onColorPickerChange('danger')"> </el-color-picker>
                    </div>
                </div>

                <!-- 菜单 -->
                <el-divider content-position="left">{{ $t('layout.config.menuSetting') }}</el-divider>
                <div class="layout-breadcrumb-seting-bar-flex">
                    <div class="layout-breadcrumb-seting-bar-flex-label">{{ $t('layout.config.menuBar') }}</div>
                    <div class="layout-breadcrumb-seting-bar-flex-value">
                        <el-color-picker v-model="themeConfig.menuBar" size="small" @change="onBgColorPickerChange('menuBar')"> </el-color-picker>
                    </div>
                </div>

                <div class="layout-breadcrumb-seting-bar-flex">
                    <div class="layout-breadcrumb-seting-bar-flex-label">
                        {{ $t('layout.config.menuBarFontColor') }}
                    </div>
                    <div class="layout-breadcrumb-seting-bar-flex-value">
                        <el-color-picker v-model="themeConfig.menuBarColor" size="small" @change="onBgColorPickerChange('menuBarColor')"> </el-color-picker>
                    </div>
                </div>

                <div class="layout-breadcrumb-seting-bar-flex mt14">
                    <div class="layout-breadcrumb-seting-bar-flex-label">
                        {{ $t('layout.config.isMenuBarColorGradual') }}
                    </div>
                    <div class="layout-breadcrumb-seting-bar-flex-value">
                        <el-switch v-model="themeConfig.isMenuBarColorGradual" @change="onMenuBarGradualChange"></el-switch>
                    </div>
                </div>

                <!-- <div class="layout-breadcrumb-seting-bar-flex">
                    <div class="layout-breadcrumb-seting-bar-flex-label">顶栏背景</div>
                    <div class="layout-breadcrumb-seting-bar-flex-value">
                        <el-color-picker v-model="themeConfig.topBar" size="small"
                            @change="onBgColorPickerChange('topBar')">
                        </el-color-picker>
                    </div>
                </div>

                <div class="layout-breadcrumb-seting-bar-flex">
                    <div class="layout-breadcrumb-seting-bar-flex-label">分栏菜单背景</div>
                    <div class="layout-breadcrumb-seting-bar-flex-value">
                        <el-color-picker v-model="themeConfig.columnsMenuBar" size="small"
                            @change="onBgColorPickerChange('columnsMenuBar')"> </el-color-picker>
                    </div>
                </div>
                <div class="layout-breadcrumb-seting-bar-flex">
                    <div class="layout-breadcrumb-seting-bar-flex-label">顶栏默认字体颜色</div>
                    <div class="layout-breadcrumb-seting-bar-flex-value">
                        <el-color-picker v-model="themeConfig.topBarColor" size="small"
                            @change="onBgColorPickerChange('topBarColor')">
                        </el-color-picker>
                    </div>
                </div>

                <div class="layout-breadcrumb-seting-bar-flex">
                    <div class="layout-breadcrumb-seting-bar-flex-label">分栏菜单默认字体颜色</div>
                    <div class="layout-breadcrumb-seting-bar-flex-value">
                        <el-color-picker v-model="themeConfig.columnsMenuBarColor" size="small"
                            @change="onBgColorPickerChange('columnsMenuBarColor')">
                        </el-color-picker>
                    </div>
                </div>
                <div class="layout-breadcrumb-seting-bar-flex mt-2!">
                    <div class="layout-breadcrumb-seting-bar-flex-label">顶栏背景渐变</div>
                    <div class="layout-breadcrumb-seting-bar-flex-value">
                        <el-switch v-model="themeConfig.isTopBarColorGradual"
                            @change="onTopBarGradualChange"></el-switch>
                    </div>
                </div>

                <div class="layout-breadcrumb-seting-bar-flex mt14">
                    <div class="layout-breadcrumb-seting-bar-flex-label">分栏菜单背景渐变</div>
                    <div class="layout-breadcrumb-seting-bar-flex-value">
                        <el-switch v-model="themeConfig.isColumnsMenuBarColorGradual"
                            @change="onColumnsMenuBarGradualChange"></el-switch>
                    </div>
                </div> -->

                <!-- 界面设置 -->
                <el-divider content-position="left">{{ $t('layout.config.interfaceSetting') }}</el-divider>
                <div class="layout-breadcrumb-seting-bar-flex">
                    <div class="layout-breadcrumb-seting-bar-flex-label">
                        {{ $t('layout.config.isCollapse') }}
                    </div>
                    <div class="layout-breadcrumb-seting-bar-flex-value">
                        <el-switch v-model="themeConfig.isCollapse" @change="onThemeConfigChange"></el-switch>
                    </div>
                </div>
                <div class="layout-breadcrumb-seting-bar-flex mt-3.5!">
                    <div class="layout-breadcrumb-seting-bar-flex-label">
                        {{ $t('layout.config.isUniqueOpened') }}
                    </div>
                    <div class="layout-breadcrumb-seting-bar-flex-value">
                        <el-switch v-model="themeConfig.isUniqueOpened"></el-switch>
                    </div>
                </div>
                <div class="layout-breadcrumb-seting-bar-flex mt-3.5!">
                    <div class="layout-breadcrumb-seting-bar-flex-label">
                        {{ $t('layout.config.isFixedHeader') }}
                    </div>
                    <div class="layout-breadcrumb-seting-bar-flex-value">
                        <el-switch v-model="themeConfig.isFixedHeader" @change="onIsFixedHeaderChange"></el-switch>
                    </div>
                </div>
                <div class="layout-breadcrumb-seting-bar-flex mt-3.5!" :style="{ opacity: themeConfig.layout !== 'classic' ? 0.5 : 1 }">
                    <div class="layout-breadcrumb-seting-bar-flex-label">
                        {{ $t('layout.config.isClassicSplitMenu') }}
                    </div>
                    <div class="layout-breadcrumb-seting-bar-flex-value">
                        <el-switch v-model="themeConfig.isClassicSplitMenu" :disabled="themeConfig.layout !== 'classic'" @change="onClassicSplitMenuChange">
                        </el-switch>
                    </div>
                </div>

                <!-- 界面显示 -->
                <el-divider content-position="left">{{ $t('layout.config.interfaceDisplay') }}</el-divider>
                <div class="layout-breadcrumb-seting-bar-flex mt-3.5!">
                    <div class="layout-breadcrumb-seting-bar-flex-label">{{ $t('layout.config.isShowLogo') }}</div>
                    <div class="layout-breadcrumb-seting-bar-flex-value">
                        <el-switch v-model="themeConfig.isShowLogo" @change="onIsShowLogoChange"></el-switch>
                    </div>
                </div>
                <div class="layout-breadcrumb-seting-bar-flex mt-3.5!" :style="{ opacity: themeConfig.layout === 'transverse' ? 0.5 : 1 }">
                    <div class="layout-breadcrumb-seting-bar-flex-label">
                        {{ $t('layout.config.isBreadcrumb') }}
                    </div>
                    <div class="layout-breadcrumb-seting-bar-flex-value">
                        <el-switch
                            v-model="themeConfig.isBreadcrumb"
                            :disabled="themeConfig.layout === 'transverse'"
                            @change="onIsBreadcrumbChange"
                        ></el-switch>
                    </div>
                </div>
                <div class="layout-breadcrumb-seting-bar-flex mt-3.5!">
                    <div class="layout-breadcrumb-seting-bar-flex-label">
                        {{ $t('layout.config.isBreadcrumbIcon') }}
                    </div>
                    <div class="layout-breadcrumb-seting-bar-flex-value">
                        <el-switch v-model="themeConfig.isBreadcrumbIcon"></el-switch>
                    </div>
                </div>
                <div class="layout-breadcrumb-seting-bar-flex mt-3.5!">
                    <div class="layout-breadcrumb-seting-bar-flex-label">{{ $t('layout.config.isTagsview') }}</div>
                    <div class="layout-breadcrumb-seting-bar-flex-value">
                        <el-switch v-model="themeConfig.isTagsview"></el-switch>
                    </div>
                </div>
                <div class="layout-breadcrumb-seting-bar-flex mt-3.5!">
                    <div class="layout-breadcrumb-seting-bar-flex-label">
                        {{ $t('layout.config.isTagsviewIcon') }}
                    </div>
                    <div class="layout-breadcrumb-seting-bar-flex-value">
                        <el-switch v-model="themeConfig.isTagsviewIcon"></el-switch>
                    </div>
                </div>
                <div class="layout-breadcrumb-seting-bar-flex mt-3.5!">
                    <div class="layout-breadcrumb-seting-bar-flex-label">
                        {{ $t('layout.config.isCacheTagsView') }}
                    </div>
                    <div class="layout-breadcrumb-seting-bar-flex-value">
                        <el-switch v-model="themeConfig.isCacheTagsView"></el-switch>
                    </div>
                </div>
                <div class="layout-breadcrumb-seting-bar-flex mt-3.5!">
                    <div class="layout-breadcrumb-seting-bar-flex-label">
                        {{ $t('layout.config.isSortableTagsView') }}
                    </div>
                    <div class="layout-breadcrumb-seting-bar-flex-value">
                        <el-switch v-model="themeConfig.isSortableTagsView"></el-switch>
                    </div>
                </div>
                <div class="layout-breadcrumb-seting-bar-flex mt-3.5!">
                    <div class="layout-breadcrumb-seting-bar-flex-label">{{ $t('layout.config.isFooter') }}</div>
                    <div class="layout-breadcrumb-seting-bar-flex-value">
                        <el-switch v-model="themeConfig.isFooter"></el-switch>
                    </div>
                </div>
                <div class="layout-breadcrumb-seting-bar-flex mt-3.5!">
                    <div class="layout-breadcrumb-seting-bar-flex-label">{{ $t('layout.config.isGrayscale') }}</div>
                    <div class="layout-breadcrumb-seting-bar-flex-value">
                        <el-switch v-model="themeConfig.isGrayscale" @change="onAddFilterChange('grayscale')"></el-switch>
                    </div>
                </div>
                <div class="layout-breadcrumb-seting-bar-flex mt-3.5!">
                    <div class="layout-breadcrumb-seting-bar-flex-label">{{ $t('layout.config.isInvert') }}</div>
                    <div class="layout-breadcrumb-seting-bar-flex-value">
                        <el-switch v-model="themeConfig.isInvert" @change="onAddFilterChange('invert')"></el-switch>
                    </div>
                </div>

                <!-- 液态玻璃态 -->
                <el-divider content-position="left">{{ $t('layout.config.glassMode') }}</el-divider>
                <div class="layout-breadcrumb-seting-bar-flex mt-3.5!">
                    <div class="layout-breadcrumb-seting-bar-flex-label">{{ $t('layout.config.glassMode') }}</div>
                    <div class="layout-breadcrumb-seting-bar-flex-value">
                        <el-switch v-model="themeConfig.isGlassMode" @change="onGlassModeChange"></el-switch>
                    </div>
                </div>

                <!-- 玻璃壁纸（内置渐变预设 + 自定义上传，效果仅在液态玻璃态可见） -->
                <el-divider content-position="left">{{ $t('layout.config.wallpaper') }}</el-divider>
                <div class="wallpaper-grid">
                    <div v-for="wp in wallpapers" :key="wp.id" class="wallpaper-cell" @click="onWallpaperSelect(wp.id)">
                        <div
                            class="wallpaper-thumb"
                            :class="{ 'is-active': themeConfig.glassWallpaper === wp.id }"
                            :style="{ background: `var(${wp.cssVar})` }"
                            :title="$t(wp.nameKey)"
                        >
                            <span v-if="themeConfig.glassWallpaper === wp.id" class="wallpaper-thumb__check">✓</span>
                        </div>
                        <span class="wallpaper-name" :class="{ 'is-active': themeConfig.glassWallpaper === wp.id }">{{ $t(wp.nameKey) }}</span>
                    </div>
                    <div class="wallpaper-cell" @click="onCustomWallpaperClick">
                        <div
                            class="wallpaper-thumb is-custom"
                            :class="{ 'is-active': themeConfig.glassWallpaper === 'custom' }"
                            :style="themeConfig.bgImage ? { backgroundImage: `url(${themeConfig.bgImage})` } : undefined"
                            :title="$t('layout.config.wallpaperCustom')"
                        >
                            <span v-if="!themeConfig.bgImage" class="wallpaper-thumb__plus">+</span>
                            <span v-if="themeConfig.glassWallpaper === 'custom'" class="wallpaper-thumb__check">✓</span>
                        </div>
                        <span class="wallpaper-name" :class="{ 'is-active': themeConfig.glassWallpaper === 'custom' }">{{
                            $t('layout.config.wallpaperCustom')
                        }}</span>
                    </div>
                </div>
                <!-- 隐藏上传器：由「自定义」瓦片 / 更换按钮程序化触发 -->
                <el-upload
                    ref="bgUploadRef"
                    class="wallpaper-upload-hidden"
                    :auto-upload="false"
                    :show-file-list="false"
                    accept="image/*"
                    :on-change="onBgImageUpload"
                >
                    <span></span>
                </el-upload>
                <template v-if="themeConfig.glassWallpaper === 'custom' && themeConfig.bgImage">
                    <!-- 液态玻璃态下壁纸图层钉死"清晰+全不透明"(见 theme/index.css 的 backdrop 段), 模糊/不透明度滑杆已移除:
                         其缓存值曾把源图糊化/半透明化, 造成整屏底雾且下游任何材质调整都看不出效果 -->
                    <div class="wallpaper-custom-actions mt-3.5! mb-5.5!">
                        <el-button size="small" @click="triggerUpload">{{ $t('layout.config.bgImageReplace') }}</el-button>
                        <el-button size="small" text type="danger" @click="onBgImageClear">{{ $t('layout.config.bgImageClear') }}</el-button>
                    </div>
                </template>
                <div v-else class="mb-3.5!"></div>

                <!-- 磨砂程度：0=壁纸纹理完全清晰(默认零磨砂档)，调大则整屏壁纸纱层统一糊化(文字仍锐利) -->
                <div class="mb-5.5!">
                    <div class="mb-1! flex items-center justify-between">
                        <span class="text-13px">{{ $t('layout.config.glassFrost') }}</span>
                        <span class="text-12px opacity-50">
                            {{ themeConfig.glassFrost === 0 ? $t('layout.config.glassFrostClear') : `${themeConfig.glassFrost}px` }}
                        </span>
                    </div>
                    <el-slider v-model="themeConfig.glassFrost" :min="0" :max="40" :step="2" :show-tooltip="false" @change="onFrostChange" />
                </div>

                <!-- 其它设置 -->
                <el-divider content-position="left">{{ $t('layout.config.otherSetting') }}</el-divider>
                <div class="layout-breadcrumb-seting-bar-flex mt-3.5!">
                    <div class="layout-breadcrumb-seting-bar-flex-label">{{ $t('layout.config.animation') }}</div>
                    <div class="layout-breadcrumb-seting-bar-flex-value">
                        <el-select v-model="themeConfig.animation" size="small" style="width: 90px">
                            <el-option label="slide-right" value="slide-right"></el-option>
                            <el-option label="slide-left" value="slide-left"></el-option>
                            <el-option label="opacitys" value="opacitys"></el-option>
                        </el-select>
                    </div>
                </div>
                <div class="layout-breadcrumb-seting-bar-flex mt-3.5! mb-5.5!">
                    <div class="layout-breadcrumb-seting-bar-flex-label">
                        {{ $t('layout.config.columnsAsideStyle') }}
                    </div>
                    <div class="layout-breadcrumb-seting-bar-flex-value">
                        <el-select v-model="themeConfig.columnsAsideStyle" placeholder="请选择" size="small" style="width: 90px">
                            <el-option label="圆角" value="columns-round"></el-option>
                            <el-option label="卡片" value="columns-card"></el-option>
                        </el-select>
                    </div>
                </div>

                <!-- 布局切换 -->
                <el-divider content-position="left">{{ $t('layout.config.layoutSwitch') }}</el-divider>
                <div class="layout-drawer-content-flex">
                    <!-- defaults 布局 -->
                    <div class="layout-drawer-content-item" @click="onSetLayout('defaults')">
                        <section class="el-container el-circular" :class="{ 'drawer-layout-active': themeConfig.layout === 'defaults' }">
                            <aside class="el-aside" style="width: 20px"></aside>
                            <section class="el-container is-vertical">
                                <header class="el-header" style="height: 10px"></header>
                                <main class="el-main"></main>
                            </section>
                        </section>
                        <div class="layout-tips-warp" :class="{ 'layout-tips-warp-active': themeConfig.layout === 'defaults' }">
                            <div class="layout-tips-box">
                                <p class="layout-tips-txt">{{ $t('layout.config.defaults') }}</p>
                            </div>
                        </div>
                    </div>
                    <!-- classic 布局 -->
                    <div class="layout-drawer-content-item" @click="onSetLayout('classic')">
                        <section class="el-container is-vertical el-circular" :class="{ 'drawer-layout-active': themeConfig.layout === 'classic' }">
                            <header class="el-header" style="height: 10px"></header>
                            <section class="el-container">
                                <aside class="el-aside" style="width: 20px"></aside>
                                <section class="el-container is-vertical">
                                    <main class="el-main"></main>
                                </section>
                            </section>
                        </section>
                        <div class="layout-tips-warp" :class="{ 'layout-tips-warp-active': themeConfig.layout === 'classic' }">
                            <div class="layout-tips-box">
                                <p class="layout-tips-txt">{{ $t('layout.config.classic') }}</p>
                            </div>
                        </div>
                    </div>
                    <!-- transverse 布局 -->
                    <div class="layout-drawer-content-item" @click="onSetLayout('transverse')">
                        <section class="el-container is-vertical el-circular" :class="{ 'drawer-layout-active': themeConfig.layout === 'transverse' }">
                            <header class="el-header" style="height: 10px"></header>
                            <section class="el-container">
                                <section class="el-container is-vertical">
                                    <main class="el-main"></main>
                                </section>
                            </section>
                        </section>
                        <div class="layout-tips-warp" :class="{ 'layout-tips-warp-active': themeConfig.layout === 'transverse' }">
                            <div class="layout-tips-box">
                                <p class="layout-tips-txt">{{ $t('layout.config.transverse') }}</p>
                            </div>
                        </div>
                    </div>
                    <!-- columns 布局 -->
                    <div class="layout-drawer-content-item" @click="onSetLayout('columns')">
                        <section class="el-container el-circular" :class="{ 'drawer-layout-active': themeConfig.layout === 'columns' }">
                            <aside class="el-aside-dark" style="width: 10px"></aside>
                            <aside class="el-aside" style="width: 20px"></aside>
                            <section class="el-container is-vertical">
                                <header class="el-header" style="height: 10px"></header>
                                <main class="el-main"></main>
                            </section>
                        </section>
                        <div class="layout-tips-warp" :class="{ 'layout-tips-warp-active': themeConfig.layout === 'columns' }">
                            <div class="layout-tips-box">
                                <p class="layout-tips-txt">{{ $t('layout.config.columns') }}</p>
                            </div>
                        </div>
                    </div>
                </div>
                <!-- <div class="copy-config">
                    <el-alert title="点击下方按钮，复制布局配置去 /src/store/modules/themeConfig.ts中修改" type="warning" :closable="false"> </el-alert>
                    <el-button
                        size="small"
                        class="copy-config-btn"
                        icon="el-icon-document-copy"
                        type="primary"
                        ref="copyConfigBtnRef"
                        @click="onCopyConfigClick($event.target)"
                        >一键复制配置
                    </el-button>
                </div> -->
            </el-scrollbar>
        </el-drawer>
    </div>
</template>

<script lang="ts" setup name="layoutBreadcrumbSeting">
import { getLocal, setLocal } from '@/common/utils/storage';
import { getLightColor } from '@/common/utils/theme';
import { useThemeConfig } from '@/store/themeConfig';
import { storeToRefs } from 'pinia';
import { nextTick, onMounted, ref, watch } from 'vue';

import themes from '@/components/terminal/themes';
import { TerminalCharsetOptions } from '@/components/terminal/common';
import { useWallpaperUpload } from './useWallpaperUpload';
import { useWindowSize } from '@vueuse/core';

const copyConfigBtnRef = ref();
const { themeConfig } = storeToRefs(useThemeConfig());
const themeConfigStore = useThemeConfig();

// 获取窗口大小
const { width } = useWindowSize();

watch(width, () => {
    checkClientWidth();
});

onMounted(() => {
    nextTick(() => {
        checkClientWidth();
    });
});

// 主题颜色类配置键（均为字符串值）
type ThemeColorKey = 'primary' | 'success' | 'info' | 'warning' | 'danger' | 'terminalForeground' | 'terminalBackground' | 'terminalCursor';
// 背景颜色类配置键（均为字符串值）
type ThemeBgColorKey = 'menuBar' | 'menuBarColor' | 'topBar' | 'columnsMenuBar' | 'topBarColor' | 'columnsMenuBarColor';

// 1、全局主题
// 参与 CSS 变量的主题色（终端三色由 xterm 以 JS 值读取，不需写变量）
const CSS_COLOR_KEYS: ThemeColorKey[] = ['primary', 'success', 'info', 'warning', 'danger'];

const onColorPickerChange = (color: ThemeColorKey) => {
    if (CSS_COLOR_KEYS.includes(color)) {
        setDispatchThemeConfig();
    }
};

// 2、菜单 / 顶栏（变量名拼接与明暗梯度统一由 store 的派生入口负责，此处不再直接写 CSS 变量；bg 仅为模板侧标识来源）
const onBgColorPickerChange = (bg: ThemeBgColorKey) => {
    setDispatchThemeConfig();
    onTopBarGradualChange();
    onMenuBarGradualChange();
    onColumnsMenuBarGradualChange();
};
// 2、菜单 / 顶栏 --> 顶栏背景渐变
const onTopBarGradualChange = () => {
    setGraduaFun('.layout-navbars-breadcrumb-index', themeConfig.value.isTopBarColorGradual, themeConfig.value.topBar);
};
// 2、菜单 / 顶栏 --> 菜单背景渐变
const onMenuBarGradualChange = () => {
    setGraduaFun('.layout-container .el-aside', themeConfig.value.isMenuBarColorGradual, themeConfig.value.menuBar);
};
// 2、菜单 / 顶栏 --> 分栏菜单背景渐变
const onColumnsMenuBarGradualChange = () => {
    setGraduaFun('.layout-container .layout-columns-aside', themeConfig.value.isColumnsMenuBarColorGradual, themeConfig.value.columnsMenuBar);
};
// 2、菜单 / 顶栏 --> 背景渐变函数
const setGraduaFun = (el: string, bool: boolean, color: string) => {
    nextTick(() => {
        let els = document.querySelector(el);
        if (!els) return false;
        if (bool) els.setAttribute('style', `background-image:linear-gradient(to bottom left , ${color}, ${getLightColor(color, 0.6)})`);
        else els.setAttribute('style', `background-image:${color}`);

        const elNavbars = document.querySelector('.layout-navbars-breadcrumb-index') as HTMLElement | null;
        const elAside = document.querySelector('.layout-container .el-aside') as HTMLElement | null;
        const elColumns = document.querySelector('.layout-container .layout-columns-aside') as HTMLElement | null;
        if (elNavbars) setLocal('navbarsBgStyle', elNavbars.style.cssText);
        if (elAside) setLocal('asideBgStyle', elAside.style.cssText);
        if (elColumns) setLocal('columnsBgStyle', elColumns.style.cssText);
    });
};

// 3、界面设置 --> 菜单水平折叠
const onThemeConfigChange = () => {
    setDispatchThemeConfig();
};
// 3、界面设置 --> 固定 Header
const onIsFixedHeaderChange = () => {
    themeConfig.value.isFixedHeaderChange = themeConfig.value.isFixedHeader ? false : true;
};
// 3、界面设置 --> 经典布局分割菜单
const onClassicSplitMenuChange = () => {
    themeConfig.value.isBreadcrumb = false;
};
// 4、界面显示 --> 侧边栏 Logo
const onIsShowLogoChange = () => {
    themeConfig.value.isShowLogoChange = themeConfig.value.isShowLogo ? false : true;
};
// 4、界面显示 --> 面包屑 Breadcrumb
const onIsBreadcrumbChange = () => {
    if (themeConfig.value.layout === 'classic') {
        themeConfig.value.isClassicSplitMenu = false;
    }
};

// 4、界面显示 --> 暗模式/灰色模式/色弱模式
const onAddFilterChange = (attr: string) => {
    if (attr === 'grayscale') {
        if (themeConfig.value.isGrayscale) themeConfig.value.isInvert = false;
    } else {
        if (themeConfig.value.isInvert) themeConfig.value.isGrayscale = false;
    }
    const cssAttr = attr === 'grayscale' ? `grayscale(${themeConfig.value.isGrayscale ? 1 : 0})` : `invert(${themeConfig.value.isInvert ? '80%' : '0%'})`;
    const appEle = document.querySelector('#app') as HTMLElement | null;
    if (!appEle) return;
    appEle.setAttribute('style', `filter: ${cssAttr}`);

    setLocal('appFilterStyle', appEle.style.cssText);
};

// 液态玻璃态模式切换
const onGlassModeChange = () => {
    themeConfigStore.toggleGlassMode(themeConfig.value.isGlassMode);
    setDispatchThemeConfig();
};


// 5、布局切换
const onSetLayout = (layout: string) => {
    setLocal('oldLayout', layout);
    if (themeConfig.value.layout === layout) {
        return;
    }
    themeConfig.value.layout = layout;
    themeConfig.value.isDrawer = false;
    initSetLayoutChange();
};
// 设置布局切换，重置主题样式
const initSetLayoutChange = () => {
    // themeConfig.value.menuBar = '#FFFFFF';
    // themeConfig.value.menuBarColor = '#606266';
    // themeConfig.value.topBar = '#ffffff';
    // themeConfig.value.topBarColor = '#606266';

    if (themeConfig.value.layout === 'classic') {
        themeConfig.value.isShowLogo = true;
        themeConfig.value.isBreadcrumb = true;
        themeConfig.value.isCollapse = false;
        themeConfig.value.isClassicSplitMenu = false;
    } else if (themeConfig.value.layout === 'transverse') {
        themeConfig.value.isShowLogo = true;
        themeConfig.value.isBreadcrumb = false;
        themeConfig.value.isCollapse = false;
        themeConfig.value.isClassicSplitMenu = false;
    } else if (themeConfig.value.layout === 'columns') {
        themeConfig.value.isShowLogo = true;
        themeConfig.value.isBreadcrumb = true;
        themeConfig.value.isCollapse = false;
        themeConfig.value.isClassicSplitMenu = false;
    } else {
        themeConfig.value.isShowLogo = false;
        themeConfig.value.isBreadcrumb = true;
        themeConfig.value.isCollapse = false;
        themeConfig.value.isClassicSplitMenu = false;
    }

    initLayoutChangeFun();
};
// 设置布局切换函数
const initLayoutChangeFun = () => {
    onBgColorPickerChange('menuBar');
    onBgColorPickerChange('menuBarColor');
    onBgColorPickerChange('topBar');
    onBgColorPickerChange('topBarColor');
};
// 关闭弹窗时，初始化变量。变量用于处理 proxy.$refs.layoutScrollbarRef.update()
const onDrawerClose = () => {
    themeConfig.value.isFixedHeaderChange = false;
    themeConfig.value.isShowLogoChange = false;
    themeConfig.value.isDrawer = false;
};

// 主题配置变更后重新派生并写入 CSS 变量
// （themeConfig 本体由 App.vue 深度监听持久化；旧版此处存整份 html 内联 cssText 并在下次启动回放，
// 会把上一会话的明暗相关变量固定注入当前模式，导致暗色底配亮色文字而看似空白）
const setDispatchThemeConfig = () => {
    themeConfigStore.applyCustomThemeVars();
};

// 壁纸域（内置选择 / 磨砂 / 自定义上传）收在 composable，SFC 只做模板绑定
const { bgUploadRef, wallpapers, onWallpaperSelect, onFrostChange, triggerUpload, onCustomWallpaperClick, onBgImageUpload, onBgImageClear } =
    useWallpaperUpload(setDispatchThemeConfig);
// 一键复制配置
const onCopyConfigClick = () => {
    let copyThemeConfig = getLocal('themeConfig');
    copyThemeConfig.isDrawer = false;
};

const checkClientWidth = () => {
    let oldLayout = getLocal('oldLayout');
    if (!oldLayout) {
        oldLayout = themeConfig.value.layout;
        setLocal('oldLayout', themeConfig.value.layout);
    }
    if (width.value < 1000) {
        themeConfig.value.isCollapse = false;
        themeConfig.value.layout = 'defaults';
    } else {
        themeConfig.value.layout = oldLayout ? oldLayout : 'defaults';
    }

    themeConfig.value.isDrawer = false;
    initSetLayoutChange();
    themeConfig.value.isCollapse = false;
};
</script>

<style scoped>
:deep(.el-drawer) {
  --el-drawer-padding-primary: unset !important;
}
:deep(.el-drawer) .el-drawer__header {
  padding: 0 15px !important;
  height: 50px;
  display: flex;
  align-items: center;
  margin-bottom: 0 !important;
  border-bottom: 1px solid var(--el-border-color);
}
:deep(.el-drawer) .el-drawer__body {
  width: 100%;
  height: 100%;
  overflow: auto;
}

.layout-breadcrumb-seting-bar :deep(.el-scrollbar__view) {
  padding: 0 15px;
  overflow-x: hidden !important;
}
.layout-breadcrumb-seting-bar .layout-breadcrumb-seting-bar-flex {
  display: flex;
  align-items: center;
}
.layout-breadcrumb-seting-bar .layout-breadcrumb-seting-bar-flex-label {
  flex: 1;
  color: var(--el-text-color-regular);
}
.layout-breadcrumb-seting-bar .layout-drawer-content-flex {
  overflow: hidden;
  display: flex;
  flex-wrap: wrap;
  align-content: flex-start;
  margin: 0 -5px;
}
.layout-breadcrumb-seting-bar .layout-drawer-content-flex .layout-drawer-content-item {
  width: 50%;
  height: 70px;
  cursor: pointer;
  border: 1px solid transparent;
  position: relative;
  padding: 5px;
}
.layout-breadcrumb-seting-bar .layout-drawer-content-flex .layout-drawer-content-item .el-container {
  height: 100%;
}
.layout-breadcrumb-seting-bar .layout-drawer-content-flex .layout-drawer-content-item .el-container .el-aside-dark {
  background-color: var(--color-seting-header);
}
.layout-breadcrumb-seting-bar .layout-drawer-content-flex .layout-drawer-content-item .el-container .el-aside {
  background-color: var(--color-seting-aside);
}
.layout-breadcrumb-seting-bar .layout-drawer-content-flex .layout-drawer-content-item .el-container .el-header {
  background-color: var(--color-seting-header);
}
.layout-breadcrumb-seting-bar .layout-drawer-content-flex .layout-drawer-content-item .el-container .el-main {
  background-color: var(--color-seting-main);
}
.layout-breadcrumb-seting-bar .layout-drawer-content-flex .layout-drawer-content-item .el-circular {
  border-radius: 2px;
  overflow: hidden;
  border: 1px solid transparent;
  transition: border-color 0.2s var(--ease-out-quart);
}
.layout-breadcrumb-seting-bar .layout-drawer-content-flex .layout-drawer-content-item .drawer-layout-active {
  border: 1px solid;
  border-color: var(--el-color-primary);
}
.layout-breadcrumb-seting-bar .layout-drawer-content-flex .layout-drawer-content-item .layout-tips-warp,
.layout-breadcrumb-seting-bar .layout-drawer-content-flex .layout-drawer-content-item .layout-tips-warp-active {
  transition: border-color 0.2s var(--ease-out-quart);
  position: absolute;
  left: 50%;
  top: 50%;
  transform: translate(-50%, -50%);
  border: 1px solid;
  border-color: var(--el-color-primary-light-4);
  border-radius: 100%;
  padding: 4px;
}
.layout-breadcrumb-seting-bar .layout-drawer-content-flex .layout-drawer-content-item .layout-tips-warp .layout-tips-box,
.layout-breadcrumb-seting-bar .layout-drawer-content-flex .layout-drawer-content-item .layout-tips-warp-active .layout-tips-box {
  transition: inherit;
  width: 30px;
  height: 30px;
  z-index: 9;
  border: 1px solid;
  border-color: var(--el-color-primary-light-4);
  border-radius: 100%;
}
.layout-breadcrumb-seting-bar .layout-drawer-content-flex .layout-drawer-content-item .layout-tips-warp .layout-tips-box .layout-tips-txt,
.layout-breadcrumb-seting-bar .layout-drawer-content-flex .layout-drawer-content-item .layout-tips-warp-active .layout-tips-box .layout-tips-txt {
  transition: inherit;
  position: relative;
  top: 5px;
  font-size: var(--font-size-xs);
  line-height: 1;
  letter-spacing: 2px;
  white-space: nowrap;
  color: var(--el-color-primary-light-4);
  text-align: center;
  transform: rotate(30deg);
  left: -1px;
  background-color: var(--color-seting-main);
  width: 32px;
  height: 17px;
  line-height: 17px;
}
.layout-breadcrumb-seting-bar .layout-drawer-content-flex .layout-drawer-content-item .layout-tips-warp-active {
  border: 1px solid;
  border-color: var(--el-color-primary);
}
.layout-breadcrumb-seting-bar .layout-drawer-content-flex .layout-drawer-content-item .layout-tips-warp-active .layout-tips-box {
  border: 1px solid;
  border-color: var(--el-color-primary);
}
.layout-breadcrumb-seting-bar .layout-drawer-content-flex .layout-drawer-content-item .layout-tips-warp-active .layout-tips-box .layout-tips-txt {
  color: var(--el-color-primary) !important;
  background-color: var(--color-seting-main) !important;
}
.layout-breadcrumb-seting-bar .layout-drawer-content-flex .layout-drawer-content-item:hover .el-circular {
  transition: border-color 0.2s var(--ease-out-quart);
  border: 1px solid;
  border-color: var(--el-color-primary);
}
.layout-breadcrumb-seting-bar .layout-drawer-content-flex .layout-drawer-content-item:hover .layout-tips-warp {
  transition: border-color 0.2s var(--ease-out-quart);
  border-color: var(--el-color-primary);
}
.layout-breadcrumb-seting-bar .layout-drawer-content-flex .layout-drawer-content-item:hover .layout-tips-warp .layout-tips-box {
  transition: inherit;
  border-color: var(--el-color-primary);
}
.layout-breadcrumb-seting-bar .layout-drawer-content-flex .layout-drawer-content-item:hover .layout-tips-warp .layout-tips-box .layout-tips-txt {
  transition: inherit;
  color: var(--el-color-primary) !important;
  background-color: var(--color-seting-main) !important;
}
.layout-breadcrumb-seting-bar .copy-config {
  margin: 10px 0;
}
.layout-breadcrumb-seting-bar .copy-config .copy-config-btn {
  width: 100%;
  margin-top: 15px;
}
.layout-breadcrumb-seting-bar .copy-config .copy-config-last-btn {
  margin: 10px 0 0;
}
.layout-breadcrumb-seting-bar .wallpaper-grid {
  display: grid;
  grid-template-columns: repeat(3, 1fr);
  gap: 8px;
  margin-top: 4px;
}
.layout-breadcrumb-seting-bar .wallpaper-cell {
  display: flex;
  flex-direction: column;
  align-items: center;
  gap: 4px;
  cursor: pointer;
}
.layout-breadcrumb-seting-bar .wallpaper-thumb {
  position: relative;
  width: 100%;
  height: 44px;
  border-radius: 8px;
  background-size: cover;
  background-position: center;
  border: 1px solid var(--el-border-color);
  transition: box-shadow 0.2s ease, transform 0.2s ease;
}
.layout-breadcrumb-seting-bar .wallpaper-thumb.is-custom {
  display: flex;
  align-items: center;
  justify-content: center;
  color: var(--el-text-color-secondary);
  background-color: var(--el-fill-color-lighter);
  border-style: dashed;
}
.layout-breadcrumb-seting-bar .wallpaper-thumb.is-active {
  box-shadow: 0 0 0 2px var(--el-color-primary);
  transform: scale(1.04);
}
.layout-breadcrumb-seting-bar .wallpaper-thumb__check {
  position: absolute;
  top: -6px;
  right: -6px;
  width: 16px;
  height: 16px;
  font-size: var(--font-size-xs);
  line-height: 16px;
  color: var(--el-color-white);
  text-align: center;
  background: var(--el-color-primary);
  border-radius: 50%;
}
.layout-breadcrumb-seting-bar .wallpaper-thumb__plus {
  font-size: var(--font-size-xl);
  line-height: 1;
}
.layout-breadcrumb-seting-bar .wallpaper-name {
  font-size: var(--font-size-xs);
  line-height: 1;
  color: var(--el-text-color-secondary);
}
.layout-breadcrumb-seting-bar .wallpaper-name.is-active {
  font-weight: 500;
  color: var(--el-color-primary);
}
.layout-breadcrumb-seting-bar .wallpaper-upload-hidden {
  display: none;
}
.layout-breadcrumb-seting-bar .wallpaper-custom-actions {
  display: flex;
  gap: 8px;
  align-items: center;
}
</style>
