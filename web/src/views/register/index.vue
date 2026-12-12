<template>
  <AuthCard title="创建账号">
    <el-form
      ref="formRef"
      :model="form"
      :rules="rules"
      size="large"
      :validate-on-rule-change="false"
      @keyup.enter="onSubmit"
    >
      <el-form-item prop="username">
        <el-input
          v-model="form.username"
          placeholder="用户名（3-32 位字母数字下划线）"
          :prefix-icon="User"
        />
      </el-form-item>
      <el-form-item prop="password">
        <el-input
          v-model="form.password"
          type="password"
          show-password
          placeholder="密码（8-72 位）"
          :prefix-icon="Lock"
        />
      </el-form-item>

      <!-- 身份选择放在密码下面：绝大多数人只是注册普通账号，
           把它放最前面会让每个人都要先做一个与自己无关的选择。 -->
      <el-form-item prop="role" class="reg__role">
        <el-radio-group v-model="form.role">
          <el-radio value="user">我是普通用户</el-radio>
          <el-radio value="admin">我是管理员</el-radio>
        </el-radio-group>
      </el-form-item>

      <!-- 口令就在「注册并登录」正上方，而且始终占着这块位置：
           切换身份时它只变显隐、不插入不删除，下面的按钮和上面的单选框都不会上下跳。
           用 visibility 而不是 v-if——v-if 会把这一块从文档流里抽走，
           一切换身份整页就长高一百像素。 -->
      <div class="reg__admin" :class="{ 'is-hidden': form.role !== 'admin' }" :aria-hidden="form.role !== 'admin'">
        <el-form-item prop="adminToken">
          <el-input
            v-model="form.adminToken"
            type="password"
            show-password
            placeholder="管理员口令"
            :prefix-icon="Key"
          />
        </el-form-item>
      </div>

      <el-button type="primary" class="reg__submit" :loading="loading" @click="onSubmit">
        注册并登录
      </el-button>
    </el-form>

    <template #foot>
      已有账号？<router-link to="/login">直接登录</router-link>
    </template>
  </AuthCard>
</template>

<script setup lang="ts">
import { computed, reactive, ref, watch } from 'vue'
import { useRouter } from 'vue-router'
import { ElMessage, type FormInstance, type FormRules } from 'element-plus'
import { Key, Lock, User } from '@element-plus/icons-vue'
import AuthCard from '@/components/AuthCard.vue'
import { useUserStore } from '@/store/modules/user'

const router = useRouter()
const userStore = useUserStore()
const formRef = ref<FormInstance>()
const loading = ref(false)

const form = reactive({
  username: '',
  password: '',
  role: 'user' as 'user' | 'admin',
  adminToken: '',
})

// 口令只在选了管理员时才是必填。
// 用 computed 让规则跟着身份变：写死 required 的话，普通用户会被一个
// 根本没显示的字段拦住，点注册没有任何反应，很难自己看出原因。
//
// 所有规则的 trigger 都是空数组 = 哪个事件都不触发，只有点按钮时
// 手动 validate() 才跑。写 blur 的话，点一下密码框再点空白就红一片。
const rules = computed<FormRules>(() => ({
  username: [{ required: true, message: '请输入用户名', trigger: [] }],
  password: [{ required: true, message: '请输入密码', trigger: [] }],
  role: [{ required: true, message: '请选择身份', trigger: [] }],
  adminToken:
    form.role === 'admin'
      ? [{ required: true, message: '请输入管理员口令', trigger: [] }]
      : [],
}))

// 开始输入就撤掉该字段的红字：报错只该出现在「点了注册却没填」那一刻。
for (const field of ['username', 'password', 'adminToken'] as const) {
  watch(
    () => form[field],
    () => formRef.value?.clearValidate(field),
  )
}

// 切身份时清掉口令那一条的报错：从「管理员」切回「普通用户」再切回来，
// 上次的红字会原地留着，而这时用户什么都还没做。
watch(
  () => form.role,
  () => formRef.value?.clearValidate('adminToken'),
)

async function onSubmit() {
  if (!formRef.value) return
  const valid = await formRef.value.validate().catch(() => false)
  if (!valid) return
  loading.value = true
  try {
    // 注册接口不自动登录，store.register 内部会再调一次登录拿 token。
    await userStore.register({
      username: form.username,
      password: form.password,
      role: form.role,
      admin_token: form.role === 'admin' ? form.adminToken : undefined,
    })
    ElMessage.success(form.role === 'admin' ? '管理员账号已创建' : '注册成功')
    router.replace('/articles')
  } finally {
    loading.value = false
  }
}
</script>

<style scoped>
.reg__role {
  /* 单选组自带一点左边距，和上面两个输入框的左边缘对不齐；
     这里把元素内的第一项推回 0，视觉上三个控件一条竖线。 */
  margin-bottom: 4px;
}

/* 口令区块常驻。隐藏时只把内容藏起来、位置留着，
   切换身份时整页的高度与按钮位置都保持不变。 */
.reg__admin {
  /* 与上面几个表单项的间距对齐，显隐切换时这一块的起点不动。 */
  margin-top: 2px;
  transition: opacity 0.12s;
}

.reg__admin.is-hidden {
  /* visibility 而不是 display：占位保留，且隐藏的输入框不会被 Tab 到。 */
  visibility: hidden;
  opacity: 0;
  pointer-events: none;
}

/* 按钮跟着口令区一起下移，不再压在口令框上。 */
.reg__submit {
  margin-top: 4px;
  width: 100%;
}
</style>
