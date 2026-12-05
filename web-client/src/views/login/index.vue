<template>
  <div class="login-page">
    <div class="login-glow" />
    <div class="login-card">
      <div class="brand">
        <div class="logo"><el-icon><Cpu /></el-icon></div>
        <div>
          <div class="brand-title">玄同<em>C2</em></div>
          <div class="brand-sub">红队控制平台</div>
        </div>
      </div>

      <div class="login-title">操作员登录</div>
      <div class="login-desc">使用 master 用户库中的账号进入授权控制台</div>

      <el-form ref="form" :model="form" :rules="rules" size="small" @submit.prevent="submit">
        <el-form-item prop="username">
          <el-input
            v-model="form.username"
            prefix-icon="el-icon-user"
            placeholder="用户名"
            autocomplete="username"
          />
        </el-form-item>
        <el-form-item prop="password">
          <el-input
            v-model="form.password"
            type="password"
            prefix-icon="el-icon-lock"
            placeholder="口令"
            show-password
            autocomplete="current-password"
            @keyup.enter="submit"
          />
        </el-form-item>

        <!-- 图片验证码：仅在服务端表示「连续口令失败次数过多」时出现 -->
        <el-form-item v-if="captchaRequired" prop="captchaCode">
          <div class="captcha-row">
            <el-input
              ref="captchaInput"
              v-model="form.captchaCode"
              class="captcha-input"
              placeholder="图片验证码"
              maxlength="6"
              autocomplete="off"
              spellcheck="false"
              @keyup.enter="submit"
            />
            <button
              type="button"
              class="captcha-thumb"
              title="点击更换验证码"
              aria-label="图片验证码，点击更换"
              @click="refreshCaptcha"
            >
              <img
                v-if="captcha.image"
                :src="captcha.image"
                class="captcha-image"
                alt="图片验证码"
              />
              <span v-else class="captcha-placeholder">
                {{ captchaLoading ? '加载中' : '点击加载' }}
              </span>
            </button>
          </div>
          <div class="captcha-hint">
            <span>验证码不区分大小写，共 6 位</span>
            <button type="button" class="captcha-refresh" @click="refreshCaptcha">
              换一张
            </button>
          </div>
        </el-form-item>

        <el-button type="primary" class="login-btn" :loading="loading" @click="submit">
          登 录
        </el-button>
      </el-form>

      <div class="login-foot">
        <div>授权安全测试专用 · 请勿用于未授权场景</div>
        <div
          class="login-version"
          :title="'RPC ' + rpcProtocolVersion + ' · 契约 ' + contractVersion"
        >
          玄同 C2 v{{ appVersion }}
        </div>
      </div>
    </div>
  </div>
</template>

<script>
import { getLoginCaptcha } from '@/api/auth'

export default {
  name: 'Login',
  data() {
    return {
      loading: false,
      form: { username: '', password: '', captchaCode: '' },
      // 图片验证码只在服务端要求时展示：初始不请求、不占位。
      captchaRequired: false,
      captcha: { id: '', image: '' },
      captchaLoading: false
    }
  },
  computed: {
    rules() {
      const rules = {
        username: [{ required: true, message: '请输入用户名', trigger: 'blur' }],
        password: [{ required: true, message: '请输入口令', trigger: 'blur' }]
      }
      if (this.captchaRequired) {
        rules.captchaCode = [
          { required: true, message: '请输入图片验证码', trigger: 'blur' },
          { len: 6, message: '验证码为 6 位字母数字', trigger: 'blur' }
        ]
      }
      return rules
    },
    appVersion() {
      return this.$store.state.version || '1.0.0'
    },
    rpcProtocolVersion() {
      return this.$store.state.rpcProtocolVersion || '1.0.0'
    },
    contractVersion() {
      return this.$store.state.contractVersion || 'xt-worker-contract/v1'
    }
  },
  created() {
    // 未登录也能读取版本；失败时沿用本地兜底值，不阻塞登录。
    this.$store.dispatch('loadVersion').catch(() => {})
  },
  methods: {
    submit() {
      this.$refs.form.validate(async (valid) => {
        if (!valid) return
        this.loading = true
        try {
          const payload = { username: this.form.username, password: this.form.password }
          if (this.captchaRequired) {
            payload.captcha_id = this.captcha.id
            payload.captcha_code = this.form.captchaCode
          }
          await this.$store.dispatch('login', payload)
          await this.$store.dispatch('getInfo')
          const redirect = this.$route.query.redirect || '/dashboard'
          this.$router.replace(redirect)
        } catch (e) {
          // 错误提示由请求拦截器统一展示，这里只处理「需要验证码」的状态流转。
          await this.handleLoginError(e)
        } finally {
          this.loading = false
        }
      })
    },

    /**
     * handleLoginError 处理登录失败后的验证码状态。
     *
     * - 失败响应带 data.captcha_required：说明连续口令失败达阈值，展示验证码行
     *   并取一张新图（服务端每次校验都会消费验证码，旧图不能再用）；
     * - 业务码 428 是验证码缺失/错误/过期：换一张，保留用户名与口令输入。
     */
    async handleLoginError(error) {
      const payload = error && error.payload
      if (!payload || !payload.data || !payload.data.captcha_required) return
      this.captchaRequired = true
      await this.refreshCaptcha()
      this.$nextTick(() => {
        if (this.$refs.captchaInput) this.$refs.captchaInput.focus()
      })
    },

    /** refreshCaptcha 取一张新验证码并清空已输入的答案。 */
    async refreshCaptcha() {
      this.captchaLoading = true
      this.captcha = { id: '', image: '' }
      this.form.captchaCode = ''
      try {
        const data = await getLoginCaptcha()
        this.captcha = { id: data.captcha_id || '', image: data.image || '' }
      } catch (e) {
        /* 错误提示由请求拦截器统一展示；图片位显示「点击加载」供人工重试 */
        this.captcha = { id: '', image: '' }
      } finally {
        this.captchaLoading = false
      }
    }
  }
}
</script>

<style scoped>
.login-page {
  position: relative;
  height: 100%;
  display: flex;
  align-items: center;
  justify-content: center;
  padding: 24px 16px calc(24px + env(safe-area-inset-bottom, 0px));
  overflow: auto;
  background:
    radial-gradient(900px 420px at 18% 8%, rgba(18, 216, 154, 0.1), transparent 62%),
    radial-gradient(780px 380px at 88% 100%, rgba(56, 189, 248, 0.08), transparent 60%),
    var(--c2-bg);
}
.login-glow {
  position: absolute;
  width: 520px;
  height: 520px;
  border-radius: 50%;
  background: rgba(18, 216, 154, 0.06);
  filter: blur(90px);
  top: -180px;
  left: -120px;
}
.login-card {
  position: relative;
  width: 376px;
  max-width: 100%;
  padding: 32px 30px 24px;
  background: linear-gradient(180deg, rgba(22, 32, 45, 0.96), rgba(13, 19, 27, 0.98));
  border: 1px solid var(--c2-border-light);
  border-radius: 12px;
  box-shadow: var(--c2-shadow);
}
.brand {
  display: flex;
  align-items: center;
  gap: 11px;
  margin-bottom: 28px;
}
.logo {
  width: 38px;
  height: 38px;
  border-radius: 9px;
  background: linear-gradient(135deg, var(--c2-primary), #0aa5c9);
  color: #04150e;
  display: flex;
  align-items: center;
  justify-content: center;
  font-size: 21px;
  box-shadow: 0 0 18px rgba(18, 216, 154, 0.35);
}
.brand-title {
  font-size: 17px;
  font-weight: 700;
  letter-spacing: 1.6px;
  line-height: 1.1;
}
.brand-title em {
  font-style: normal;
  color: var(--c2-primary);
  margin-left: 3px;
}
.brand-sub {
  font-size: 10.5px;
  color: var(--c2-text-3);
  letter-spacing: 1.8px;
  margin-top: 4px;
}
.login-title {
  font-size: 18px;
  font-weight: 600;
}
.login-desc {
  font-size: 12px;
  color: var(--c2-text-3);
  margin: 6px 0 20px;
}
.login-btn {
  width: 100%;
  margin-top: 4px;
}

/* 验证码行：输入框自适应，缩略图固定 3:1（与 240×80 的源图同比例，不裁切）。 */
.captcha-row {
  display: flex;
  align-items: center;
  gap: 10px;
  width: 100%;
}
.captcha-input {
  flex: 1 1 auto;
  min-width: 0;
}
.captcha-thumb {
  flex: 0 0 126px;
  width: 126px;
  height: 42px;
  padding: 0;
  border: 1px solid var(--c2-border-light);
  border-radius: 4px;
  background: #0b1219;
  overflow: hidden;
  cursor: pointer;
  display: flex;
  align-items: center;
  justify-content: center;
}
.captcha-thumb:hover {
  border-color: var(--c2-primary);
}
.captcha-image {
  display: block;
  width: 100%;
  height: 100%;
}
.captcha-placeholder {
  font-size: 11px;
  color: var(--c2-text-3);
}
.captcha-hint {
  width: 100%;
  margin-top: 6px;
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 8px;
  font-size: 11px;
  line-height: 1;
  color: var(--c2-text-3);
}
.captcha-refresh {
  padding: 0;
  border: 0;
  background: none;
  color: var(--c2-primary);
  font-size: 11px;
  cursor: pointer;
}
.captcha-refresh:hover {
  text-decoration: underline;
}

.login-foot {
  margin-top: 22px;
  text-align: center;
  font-size: 11px;
  color: var(--c2-text-4);
  letter-spacing: 0.4px;
}
.login-version {
  margin-top: 5px;
  font-family: var(--c2-font-mono, monospace);
  font-size: 10.5px;
  color: var(--c2-text-3);
  letter-spacing: 0.3px;
}

@media (max-width: 480px) {
  .login-page {
    align-items: flex-start;
    padding-top: max(10vh, 28px);
  }
  .login-card {
    padding: 24px 20px 20px;
    border-radius: 10px;
  }
  .login-glow {
    width: 320px;
    height: 320px;
    top: -140px;
    left: -100px;
    filter: blur(70px);
  }
  .brand {
    margin-bottom: 22px;
  }
  .login-foot {
    margin-top: 18px;
  }
  .captcha-row {
    gap: 8px;
  }
  .captcha-thumb {
    flex-basis: 108px;
    width: 108px;
    height: 36px;
  }
  .captcha-hint {
    flex-wrap: wrap;
  }
}
</style>
