<script setup>
import BrandMark from './BrandMark.vue'

defineProps({
  oauthConfigured: { type: Boolean, default: false },
  authError: { type: String, default: '' },
  userCount: { type: Number, default: -1 },
})
</script>

<template>
  <div class="login">
    <div class="login-inner">
      <div class="login-copy">
        <div class="login-eyebrow"><i></i> self-hosted · github stars</div>

        <h1>把散落的星星<br /><em>收进一座星图</em></h1>

        <p class="lede">
          Starfolio 是只属于你的 GitHub Star 观测台。同步、分类、检索、备注——数据留在你自己的数据库里，
          没有人替你决定哪些收藏值得被看见。
        </p>

        <div class="login-cta">
          <a v-if="oauthConfigured" href="/api/auth/login" class="btn btn-primary cta">
            <svg width="17" height="17" viewBox="0 0 24 24" fill="currentColor" aria-hidden="true">
              <path d="M12 .5a12 12 0 0 0-3.79 23.4c.6.11.82-.26.82-.58v-2.2c-3.34.73-4.04-1.42-4.04-1.42-.55-1.4-1.34-1.77-1.34-1.77-1.1-.75.08-.73.08-.73 1.21.08 1.85 1.24 1.85 1.24 1.08 1.84 2.82 1.31 3.5 1 .11-.78.42-1.31.76-1.61-2.67-.3-5.47-1.33-5.47-5.93 0-1.31.47-2.38 1.24-3.22-.13-.3-.54-1.52.12-3.18 0 0 1-.32 3.3 1.23a11.4 11.4 0 0 1 6 0c2.3-1.55 3.3-1.23 3.3-1.23.66 1.66.25 2.88.12 3.18.77.84 1.24 1.91 1.24 3.22 0 4.61-2.81 5.62-5.49 5.92.43.37.81 1.1.81 2.22v3.29c0 .32.22.7.83.58A12 12 0 0 0 12 .5z" />
            </svg>
            使用 GitHub 登录
          </a>
          <button v-else class="btn cta" disabled>等待配置 GitHub OAuth</button>
          <span class="hint">只读取你的 public star 列表 · 可随时撤销</span>
        </div>

        <!-- Social proof sits above the feature list: a first-time visitor asks
             "does anyone else use this?" before they read what it does. -->
        <div v-if="userCount >= 0" class="login-users">
          <span class="lu-num">{{ userCount }}</span>
          <span class="lu-text">位星友已在这里整理自己的 Star</span>
        </div>

        <ul class="feat-list">
          <li><b>01</b> 全量同步 Stars</li>
          <li><b>02</b> AI 读 README 写简介</li>
          <li><b>03</b> 固定类别智能归档</li>
          <li><b>04</b> 标签、备注与全文检索</li>
          <li><b>05</b> 数据只留在自己的库</li>
          <li><b>06</b> 单二进制 / Docker 自托管</li>
        </ul>

        <div v-if="!oauthConfigured" class="setup-hint">
          <div class="label">setup required</div>
          <p class="muted" style="margin: 8px 0 0; font-size: 12.5px">
            复制项目根目录的 <code>.env.example</code> 为 <code>.env</code>，填写 OAuth App 凭据后重启服务：
          </p>
          <pre>GITHUB_CLIENT_ID=your_client_id
GITHUB_CLIENT_SECRET=your_client_secret
GITHUB_REDIRECT_URL=http://localhost:8080/api/auth/callback</pre>
        </div>

        <div v-if="authError" class="auth-error">{{ authError }}</div>
      </div>

      <div class="login-visual" aria-hidden="true">
        <div class="orbit">
          <div class="ring r1"></div>
          <div class="ring r2"></div>
          <div class="ring r3"></div>
          <div class="reticle"></div>
          <div class="spin fast"><span class="sat" style="top: 6%; left: 47%"></span></div>
          <div class="spin rev"><span class="sat amber" style="top: 47%; left: 95%"></span></div>
          <div class="spin"><span class="sat" style="top: 84%; left: 24%"></span></div>
        </div>
        <div class="core"><BrandMark :size="82" /></div>
        <div class="orbit-caption">github · stars · orbit</div>
      </div>
    </div>
  </div>
</template>
