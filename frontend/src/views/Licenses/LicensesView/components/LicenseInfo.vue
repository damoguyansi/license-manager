<template>
  <div class="license-info-container" v-loading="loading">
    <el-dialog
      v-model="deviceOpVisible"
      class="device-op-dialog"
      :title="t('pages.licenses.detail.licenseInfo.deviceOps.dialogTitle')"
      width="760px"
      destroy-on-close
    >
      <div v-loading="deviceOpLoading" class="device-op-body">
        <el-alert
          v-if="deviceOpState?.pending"
          :title="deviceOpPendingTitle"
          :type="['expired', 'persist_failed'].includes(deviceOpState.pending.status) ? 'warning' : 'info'"
          :closable="false"
          show-icon
        />

        <div v-if="latestSnapshot" class="device-op-block">
          <h4>{{ t('pages.licenses.detail.licenseInfo.deviceOps.refreshTitle') }}</h4>
          <el-descriptions :column="2" border size="small">
            <el-descriptions-item :label="t('pages.licenses.detail.licenseInfo.deviceOps.state')">
              {{ deviceOpStatusLabel(latestSnapshot.status) }}
            </el-descriptions-item>
            <el-descriptions-item :label="t('pages.licenses.detail.licenseInfo.deviceOps.sampledAt')">
              {{ latestSnapshot.sampled_at ? formatSampleTime(latestSnapshot.sampled_at) : '—' }}
            </el-descriptions-item>
            <el-descriptions-item v-if="latestSnapshot.received_at" :label="t('pages.licenses.detail.licenseInfo.deviceOps.receivedAt')">
              {{ formatDateTime(latestSnapshot.received_at) }}
            </el-descriptions-item>
            <el-descriptions-item :label="t('pages.licenses.detail.licenseInfo.deviceOps.accountRatio')">
              {{ deviceOpAccountsText(latestSnapshot) }}
            </el-descriptions-item>
            <el-descriptions-item :label="t('pages.licenses.detail.licenseInfo.deviceOps.proxyRatio')">
              {{ deviceOpProxiesText(latestSnapshot) }}
            </el-descriptions-item>
            <el-descriptions-item :label="t('pages.licenses.detail.licenseInfo.deviceOps.load')">
              {{ deviceOpLoadText(latestSnapshot) }}
            </el-descriptions-item>
            <el-descriptions-item v-for="field in snapshotFields" :key="field.key"
              :label="t('pages.licenses.detail.licenseInfo.deviceOps.' + field.key)">
              {{ field.value }}
            </el-descriptions-item>
            <el-descriptions-item :span="2" :label="t('pages.licenses.detail.licenseInfo.deviceOps.hardware')">
              {{ hardwareText(latestSnapshot.data?.hardware) }}
            </el-descriptions-item>
          </el-descriptions>

          <el-table
            v-if="deviceOpTaskRows.length"
            :data="deviceOpTaskRows"
            size="small"
            class="device-op-table"
          >
            <el-table-column prop="id" label="ID" min-width="160" />
            <el-table-column prop="room" :label="t('pages.licenses.detail.licenseInfo.deviceOps.room')" min-width="160" />
            <el-table-column prop="state" :label="t('pages.licenses.detail.licenseInfo.deviceOps.state')" width="120" />
            <el-table-column prop="accounts" :label="t('pages.licenses.detail.licenseInfo.deviceOps.accountCount')" width="100" />
          </el-table>
          <details v-if="latestSnapshot.data" class="device-op-details">
            <summary>JSON</summary>
            <pre class="device-op-json">{{ deviceOpPretty(latestSnapshot.data) }}</pre>
          </details>
        </div>

        <div v-if="deviceOpState?.backup" class="device-op-block">
          <h4>{{ t('pages.licenses.detail.licenseInfo.deviceOps.backupTitle') }}</h4>
          <el-descriptions :column="2" border size="small">
            <el-descriptions-item :label="t('pages.licenses.detail.licenseInfo.deviceOps.state')">
              {{ deviceOpStatusLabel(deviceOpState.backup.status) }}
            </el-descriptions-item>
            <el-descriptions-item :label="t('pages.licenses.detail.licenseInfo.deviceOps.finishedAt')">
              {{ formatDateTime(deviceOpState.backup.finished_at || '') }}
            </el-descriptions-item>
            <el-descriptions-item :label="t('pages.licenses.detail.licenseInfo.deviceOps.bytes')">
              {{ formatBytes(deviceOpState.backup.bytes) }}
            </el-descriptions-item>
            <el-descriptions-item :label="t('pages.licenses.detail.licenseInfo.deviceOps.accounts')">
              {{ deviceOpCountText(deviceOpState.backup, 'accounts') }}
            </el-descriptions-item>
            <el-descriptions-item :label="t('pages.licenses.detail.licenseInfo.deviceOps.proxies')">
              {{ deviceOpCountText(deviceOpState.backup, 'proxies') }}
            </el-descriptions-item>
            <el-descriptions-item :label="t('pages.licenses.detail.licenseInfo.deviceOps.groups')">
              {{ deviceOpCountText(deviceOpState.backup, 'groups') }}
            </el-descriptions-item>
            <el-descriptions-item
              :label="t('pages.licenses.detail.licenseInfo.deviceOps.file')"
              :span="3"
            >
              {{ deviceOpState.backup.file || '-' }}
            </el-descriptions-item>
            <el-descriptions-item
              v-if="deviceOpState.backup.error"
              :label="t('pages.licenses.detail.licenseInfo.deviceOps.error')"
              :span="3"
            >
              {{ deviceOpState.backup.error }}
            </el-descriptions-item>
          </el-descriptions>
        </div>

        <el-empty
          v-if="!latestSnapshot && !deviceOpState?.backup"
          :description="t('pages.licenses.detail.licenseInfo.deviceOps.noData')"
        />
      </div>
      <template #footer>
        <el-button @click="refreshDeviceOpState()">
          {{ t('pages.licenses.detail.licenseInfo.deviceOps.reload') }}
        </el-button>
        <el-button type="primary" @click="deviceOpVisible = false">
          {{ t('pages.licenses.detail.licenseInfo.deviceOps.close') }}
        </el-button>
      </template>
    </el-dialog>
    <el-dialog
      v-model="addLicenseVisible"
      class="license-add-dialog"
      :title="t('pages.licenses.detail.licenseModal.title')"
      width="520px"
      :close-on-click-modal="false"
      :close-on-press-escape="false"
      align-center
      @closed="resetAddForm"
    >
      <p class="dialog-description">
        {{ t('pages.licenses.detail.licenseModal.description') }}
      </p>
      <el-form
        ref="addFormRef"
        :model="addForm"
        :rules="addFormRules"
        label-position="top"
        class="license-form-dialog"
      >
        <el-form-item :label="t('pages.licenses.detail.licenseModal.fields.authorizationCode')">
          <div class="auth-code-row">
            <el-input :model-value="authorizationCodeValue" readonly />
            <el-button text type="primary" class="copy-btn" @click="handleCopyAuthorizationCode">
              {{ t('pages.licenses.detail.licenseModal.buttons.copy') }}
            </el-button>
          </div>
        </el-form-item>
        <el-form-item
          :label="t('pages.licenses.detail.licenseModal.fields.hardwareFingerprint')"
          prop="hardware_fingerprint"
        >
          <el-input
            v-model="addForm.hardware_fingerprint"
            type="textarea"
            :autosize="{ minRows: 3, maxRows: 5 }"
            :placeholder="t('pages.licenses.detail.licenseModal.placeholders.hardwareFingerprint')"
            maxlength="200"
            show-word-limit
          />
        </el-form-item>
        <el-form-item :label="t('pages.licenses.detail.licenseModal.fields.remark')" prop="remark">
          <el-input
            v-model="addForm.remark"
            type="textarea"
            :autosize="{ minRows: 3, maxRows: 5 }"
            :placeholder="t('pages.licenses.detail.licenseModal.placeholders.remark')"
            maxlength="3000"
            show-word-limit
          />
        </el-form-item>
      </el-form>
      <template #footer>
        <div class="dialog-footer">
          <el-button @click="handleDialogCancel" :disabled="submitting">
            {{ t('pages.licenses.detail.licenseModal.buttons.cancel') }}
          </el-button>
          <el-button type="primary" @click="submitAddLicense" :loading="submitting">
            {{ t('pages.licenses.detail.licenseModal.buttons.submit') }}
          </el-button>
        </div>
      </template>
    </el-dialog>

    <!-- 新增许可证按钮 -->
    <div class="action-bar">
      <el-button type="primary" @click="handleAddLicense">{{
        t('pages.licenses.detail.licenseInfo.addButton')
      }}</el-button>
    </div>

    <!-- 设备列表 -->
    <div v-if="!loading && devices.length > 0" class="devices-list">
        <div v-for="(device, index) in devices" :key="device.id" class="device-card">
        <!-- 设备头部 -->
        <div class="device-header">
          <div class="device-title-row">
              <span class="device-title">
                {{ t('pages.licenses.detail.licenseInfo.deviceTitle', { index: index + 1 }) }}
              </span>
            <el-tag :type="device.is_online ? 'success' : 'danger'" size="small">
                {{ device.is_online_display }}
            </el-tag>
          </div>
          <div class="device-info-row">
              <span class="device-info-item">
                {{ t('pages.licenses.detail.licenseInfo.deviceAddress') }}：
                {{ device.last_online_ip || device.activation_ip || '-' }}
              </span>
              <span class="device-info-item">
                {{ t('pages.licenses.detail.licenseInfo.lastActiveTime') }}：
                {{ formatDateTime(device.last_heartbeat || '') }}
              </span>
          </div>
        </div>

        <!-- 硬件信息 -->
        <div class="info-section hardware-section">
          <div class="section-header">
            <span class="section-title">
              {{ t('pages.licenses.detail.licenseInfo.hardwareSectionTitle') }}
            </span>
            <span class="section-subtitle">
              {{ t('pages.licenses.detail.licenseInfo.hardwareSectionSubtitle') }}
            </span>
          </div>
          <div class="info-grid">
            <div class="info-row">
              <div class="info-label">
                {{ t('pages.licenses.detail.licenseInfo.hardwareFingerprint') }}
              </div>
              <div class="info-value">{{ device.hardware_fingerprint || '-' }}</div>
            </div>
          </div>
        </div>

        <!-- 软件许可证 -->
        <div class="info-section license-section">
          <div class="section-header">
            <span class="section-title">
              {{ t('pages.licenses.detail.licenseInfo.softwareSectionTitle') }}
            </span>
            <span class="section-subtitle">
              {{ t('pages.licenses.detail.licenseInfo.softwareSectionSubtitle') }}
            </span>
          </div>
          <div class="license-content">
            <div class="license-row">
              <div class="license-label">
                {{ t('pages.licenses.detail.licenseInfo.licenseKey') }}
              </div>
              <div class="license-value">{{ device.license_key || '-' }}</div>
            </div>
            <div class="license-row">
              <div class="license-label">
                {{ t('pages.licenses.detail.licenseInfo.licenseStatus') }}
              </div>
              <div class="license-value status-text">
                {{
                  device.status_display ||
                  t('pages.licenses.detail.licenseInfo.statusDescription')
                }}
              </div>
            </div>
          </div>
        </div>

        <!-- 设备实况（运行中心跳上报） -->
        <div class="info-section usage-section">
          <div class="section-header">
            <span class="section-title">
              {{ t('pages.licenses.detail.licenseInfo.deviceOps.usageTitle') }}
            </span>
            <span class="section-subtitle">
              {{ device.usage_data?.sampled_at
                ? t('pages.licenses.detail.licenseInfo.deviceOps.usageSubtitle', { time: formatSampleTime(device.usage_data.sampled_at) })
                : t('pages.licenses.detail.licenseInfo.deviceOps.usageEmpty') }}
            </span>
          </div>
          <template v-if="device.usage_data?.sampled_at">
            <div class="usage-stats">
              <div class="usage-stat">
                <div class="usage-stat-label">{{ t('pages.licenses.detail.licenseInfo.deviceOps.load') }}</div>
                <div class="usage-stat-value">{{ deviceOpLoadText({ data: device.usage_data }) }}</div>
              </div>
              <div class="usage-stat">
                <div class="usage-stat-label">{{ t('pages.licenses.detail.licenseInfo.deviceOps.accountRatio') }}</div>
                <div class="usage-stat-value">{{ deviceOpAccountsText({ data: device.usage_data }) }}</div>
              </div>
              <div class="usage-stat">
                <div class="usage-stat-label">{{ t('pages.licenses.detail.licenseInfo.deviceOps.proxyRatio') }}</div>
                <div class="usage-stat-value">{{ deviceOpProxiesText({ data: device.usage_data }) }}</div>
              </div>
              <div class="usage-stat">
                <div class="usage-stat-label">{{ t('pages.licenses.detail.licenseInfo.deviceOps.activeTasks') }}</div>
                <div class="usage-stat-value">{{ device.usage_data.active_task_count ?? '—' }}</div>
              </div>
            </div>
            <div class="usage-hardware">
              <span class="usage-stat-label">{{ t('pages.licenses.detail.licenseInfo.deviceOps.hardware') }}</span>
              <span>{{ hardwareText(device.usage_data.hardware) }}</span>
            </div>
          </template>
        </div>

        <div class="download-section">
          <div class="action-group">
          <el-button
            class="device-op-btn"
            v-if="!device.usage_data?.sampled_at"
            :loading="isDeviceOpLoading(device.id, 'refresh')"
            @click="handleDeviceOp(device, 'refresh')"
          >
            {{ t('pages.licenses.detail.licenseInfo.deviceOps.refresh') }}
          </el-button>
          <el-button
            class="device-op-btn"
            :loading="isDeviceOpLoading(device.id, 'backup')"
            @click="handleDeviceOp(device, 'backup')"
          >
            {{ t('pages.licenses.detail.licenseInfo.deviceOps.backup') }}
          </el-button>
          <el-button class="device-op-btn" @click="openDeviceOpState(device)">
            {{ t('pages.licenses.detail.licenseInfo.deviceOps.viewResult') }}
          </el-button>
          </div>
          <div class="action-group">
          <el-button
            class="download-license-btn"
            type="primary"
            :loading="isDownloading(device.id)"
            @click="handleDownloadLicense(device)"
          >
            {{ t('pages.licenses.detail.licenseInfo.downloadButton') }}
          </el-button>
          <el-button
            v-if="device.status !== 'revoked'"
            class="revoke-license-btn"
            type="danger"
            plain
            :loading="isRevoking(device.id)"
            @click="handleRevokeLicense(device)"
          >
            {{ t('pages.licenses.detail.actions.revokeLicense') }}
          </el-button>
          <el-button
            v-else
            class="delete-license-btn"
            type="danger"
            :loading="isDeleting(device.id)"
            @click="handleDeleteLicense(device)"
          >
            {{ t('pages.licenses.detail.actions.deleteLicense') }}
          </el-button>
          </div>
        </div>
      </div>
    </div>

    <!-- 空状态 -->
    <div v-if="!loading && devices.length === 0" class="empty-state">
      <el-empty :description="t('pages.licenses.detail.licenseInfo.emptyDescription')">
        <el-button type="primary" @click="handleAddLicense">
          {{ t('pages.licenses.detail.licenseInfo.addButton') }}
        </el-button>
      </el-empty>
    </div>
  </div>
</template>

<script setup lang="ts">
import { ref, onMounted, watch, reactive, computed, nextTick } from 'vue'
import { ElMessage, ElMessageBox, type FormInstance, type FormRules, type MessageBoxInputData } from 'element-plus'
import { useI18n } from 'vue-i18n'
import type {
  AuthorizationCode,
  DeviceOpAction,
  DeviceOpState,
  LicenseDevice,
  LicenseDeviceCreateRequest
} from '@/api/license'
import {
  createDeviceOp,
  getDeviceOpState,
  getLicenseDevices,
  getLicenseDeviceDetail,
  createLicenseDevice,
  downloadLicenseFile,
  revokeLicense,
  deleteLicenseDevice
} from '@/api/license'
import { formatDate, formatDateTime as formatSampleTime } from '@/utils/date'

interface Props {
  licenseData: AuthorizationCode | null
}

const emit = defineEmits<{
  (e: 'licenseRevoked'): void
  (e: 'licenseDeleted'): void
}>()

const props = defineProps<Props>()
const { t } = useI18n()

const devices = ref<LicenseDevice[]>([])
const loading = ref(false)
const addLicenseVisible = ref(false)
const submitting = ref(false)
const addFormRef = ref<FormInstance>()
const addForm = reactive({
  hardware_fingerprint: '',
  remark: ''
})
const downloadingMap = reactive<Record<string, boolean>>({})
const revokingMap = reactive<Record<string, boolean>>({})
const deletingMap = reactive<Record<string, boolean>>({})

// 设备运维：待办在服务端内存，结果在平台侧目录；页面只读，不等待。
const deviceOpVisible = ref(false)
const deviceOpLoading = ref(false)
const deviceOpLicense = ref<LicenseDevice | null>(null)
const deviceOpState = ref<DeviceOpState | null>(null)
const latestSnapshot = computed(() => {
  const device = deviceOpLicense.value
  const usage = device?.usage_data
  if (usage?.sampled_at) {
    return { data: usage, sampled_at: usage.sampled_at, received_at: '', status: 'ok' }
  }
  return deviceOpState.value?.refresh
})
const deviceOpLoadingMap = reactive<Record<string, DeviceOpAction | ''>>({})

const authorizationCodeId = computed(() => props.licenseData?.id || '')
const authorizationCodeValue = computed(() => props.licenseData?.code || '--')

const validateHardware = (_rule: any, value: string, callback: (error?: Error) => void) => {
  const trimmed = value?.trim()
  if (!trimmed) {
    callback(new Error(t('pages.licenses.detail.licenseModal.validation.hardwareRequired')))
    return
  }
  if (trimmed.length > 200) {
    callback(new Error(t('pages.licenses.detail.licenseModal.validation.hardwareMax')))
    return
  }
  callback()
}

const validateRemark = (_rule: any, value: string, callback: (error?: Error) => void) => {
  const trimmed = value?.trim()
  if (trimmed && trimmed.length > 3000) {
    callback(new Error(t('pages.licenses.detail.licenseModal.validation.remarkMax')))
    return
  }
  callback()
}

const addFormRules: FormRules = {
  hardware_fingerprint: [
    { validator: validateHardware, trigger: ['blur', 'change'] }
  ],
  remark: [{ validator: validateRemark, trigger: ['blur', 'change'] }]
}

// 获取设备列表
let deviceListSequence = 0
const fetchDevices = async () => {
  const sequence = ++deviceListSequence
  if (!authorizationCodeId.value) {
    devices.value = []
    loading.value = false
    return
  }

  loading.value = true
  try {
    const response = await getLicenseDevices({
      authorization_code_id: authorizationCodeId.value,
      page: 1,
      page_size: 100
    })

    if (sequence !== deviceListSequence) return
    if (response.data?.list && response.data.list.length > 0) {
      const detailed = await Promise.all(response.data.list.map(async device => {
        try {
          const detail = await getLicenseDeviceDetail(device.id)
          return { ...device, ...detail.data } as LicenseDevice
        } catch {
          return device
        }
      }))
      if (sequence === deviceListSequence) devices.value = detailed
    } else {
      devices.value = []
    }
  } catch (error) {
    if (sequence !== deviceListSequence) return
    console.error('获取设备列表失败:', error)
    ElMessage.error(t('pages.licenses.detail.licenseInfo.messages.loadError'))
    devices.value = []
  } finally {
    if (sequence === deviceListSequence) loading.value = false
  }
}

// 组件挂载时获取数据
onMounted(() => {
  fetchDevices()
})

// 监听licenseData变化，重新获取数据
watch(
  () => authorizationCodeId.value,
  () => {
    fetchDevices()
  }
)

// 格式化日期时间
const formatDateTime = (dateTime: string) => {
  if (!dateTime) return '-'
  return formatDate(dateTime)
}

const resetAddForm = () => {
  addForm.hardware_fingerprint = ''
  addForm.remark = ''
  nextTick(() => {
    addFormRef.value?.clearValidate()
  })
}

const handleDialogCancel = () => {
  addLicenseVisible.value = false
  resetAddForm()
}

const handleAddLicense = () => {
  if (!authorizationCodeId.value) {
    ElMessage.warning(t('pages.licenses.detail.licenseModal.messages.missingAuthorization'))
    return
  }
  addLicenseVisible.value = true
  nextTick(() => {
    addFormRef.value?.clearValidate()
  })
}

const handleCopyAuthorizationCode = async () => {
  if (!authorizationCodeValue.value || authorizationCodeValue.value === '--') {
    ElMessage.warning(t('pages.licenses.detail.licenseModal.messages.missingAuthorization'))
    return
  }

  try {
    await navigator.clipboard.writeText(authorizationCodeValue.value)
    ElMessage.success(t('pages.licenses.detail.licenseModal.messages.copySuccess'))
  } catch (error) {
    console.error('复制授权码失败:', error)
    ElMessage.error(t('pages.licenses.detail.licenseModal.messages.copyError'))
  }
}

const isDownloading = (licenseId: string) => {
  return Boolean(licenseId && downloadingMap[licenseId])
}

const isRevoking = (licenseId: string) => {
  return Boolean(licenseId && revokingMap[licenseId])
}

const isDeleting = (licenseId: string) => {
  return Boolean(licenseId && deletingMap[licenseId])
}

const isDeviceOpLoading = (licenseId: string, action: DeviceOpAction) => {
  return Boolean(licenseId && deviceOpLoadingMap[licenseId] === action)
}

// 硬件配置压成一行：「型号 · 8 核 / 16 线程 · 31.8 GiB」，缺的项不显示（旧客户端整行显示 —）。
const hardwareText = (hardware?: {
  cpu_model?: unknown
  physical_cores?: unknown
  logical_threads?: unknown
  total_memory_bytes?: unknown
} | null) => {
  const positiveNumber = (value: unknown) =>
    typeof value === 'number' && Number.isFinite(value) && value > 0 ? value : undefined
  const model = typeof hardware?.cpu_model === 'string' ? hardware.cpu_model.trim() : ''
  const cores = positiveNumber(hardware?.physical_cores)
  const threads = positiveNumber(hardware?.logical_threads)
  const bytes = positiveNumber(hardware?.total_memory_bytes)
  const parts = [
    model,
    cores || threads
      ? t('pages.licenses.detail.licenseInfo.deviceOps.coresThreads', { cores: cores ?? '—', threads: threads ?? '—' })
      : '',
    bytes ? `${(bytes / 1024 ** 3).toFixed(1)} GiB` : ''
  ].filter(Boolean)
  return parts.length ? parts.join(' · ') : '—'
}

const snapshotFields = computed(() => {
  const data = latestSnapshot.value?.data
  if (!data) return []
  const fields = [
    { key: 'activeTasks', value: data.active_task_count },
    { key: 'launchWaiting', value: data.load?.launch_waiting },
    { key: 'pacer', value: data.load?.pacer_pct, unit: '%' },
    { key: 'signers', value: data.load?.signer_workers },
    { key: 'txRate', value: data.load?.tx_mbps, unit: ' Mbps' }
  ].map(({ key, value, unit }) => ({
    key, value: typeof value === 'number' ? value + (unit || '') : '—'
  }))
  if (data.revoked_at) fields.push({ key: 'revokedAt', value: formatSampleTime(data.revoked_at) })
  if (data.revoke_reason) fields.push({ key: 'revokeReason', value: data.revoke_reason })
  return fields
})

const deviceOpTaskRows = computed(() => {
  const tasks = latestSnapshot.value?.data?.tasks
  if (!Array.isArray(tasks)) return []
  return tasks.map((task: any) => ({
    id: task?.id ?? task?.task_id ?? '-',
    room: task?.room ?? task?.room_title ?? task?.web_rid ?? '-',
    state: task?.state ?? task?.status ?? '-',
    accounts: task?.accounts ?? task?.account_count ?? '-'
  }))
})

const deviceOpPendingTitle = computed(() => {
  const pending = deviceOpState.value?.pending
  if (!pending) return ''
  return t('pages.licenses.detail.licenseInfo.deviceOps.pendingTitle', {
    action: t(`pages.licenses.detail.licenseInfo.deviceOps.actions.${pending.action}`),
    status: t(`pages.licenses.detail.licenseInfo.deviceOps.status.${pending.status}`)
  })
})

const deviceOpStatusLabel = (status: string) => {
  const key = `pages.licenses.detail.licenseInfo.deviceOps.status.${status}`
  const label = t(key)
  return label === key ? status : label
}

const deviceOpCountText = (snapshot: { counts?: Record<string, number> }, key: string) => {
  const value = snapshot.counts?.[key]
  return typeof value === 'number' ? String(value) : '-'
}

const deviceOpAccountsText = (snapshot: { data?: Record<string, any> }) => {
  const accounts = snapshot.data?.accounts
  if (!accounts) return '-'
  const total = accounts.total ?? accounts.count
  const usable = accounts.usable ?? accounts.available
  if (total === undefined && usable === undefined) return '-'
  return `${total ?? '-'} / ${usable ?? '-'}`
}

const deviceOpProxiesText = (snapshot: { data?: Record<string, any> }) => {
  const proxies = snapshot.data?.proxies
  if (!proxies) return '-'
  const total = proxies.total ?? proxies.count
  const alive = proxies.alive ?? proxies.usable
  if (total === undefined && alive === undefined) return '-'
  return `${total ?? '-'} / ${alive ?? '-'}`
}

const deviceOpLoadText = (snapshot: { data?: Record<string, any> }) => {
  const load = snapshot.data?.load
  if (!load) return '-'
  const parts: string[] = []
  const cpu = load.cpu ?? load.cpu_percent
  const mem = load.mem ?? load.mem_percent
  if (typeof cpu === 'number') parts.push(`CPU ${Number(cpu.toFixed(2))}%`)
  if (typeof mem === 'number') parts.push(`MEM ${Number(mem.toFixed(2))}%`)
  return parts.length ? parts.join(' / ') : '-'
}

const formatBytes = (bytes?: number) => {
  if (!bytes || bytes <= 0) return '0 B'
  const units = ['B', 'KB', 'MB', 'GB']
  let value = bytes
  let index = 0
  while (value >= 1024 && index < units.length - 1) {
    value /= 1024
    index++
  }
  return `${value.toFixed(index === 0 ? 0 : 1)} ${units[index]}`
}

const deviceOpPretty = (value: unknown) => {
  try {
    return JSON.stringify(value, null, 2)
  } catch {
    return String(value)
  }
}

let readSequence = 0
const refreshDeviceOpState = async (quiet = false) => {
  const device = deviceOpLicense.value
  if (!device) return
  const sequence = ++readSequence
  if (!quiet) deviceOpLoading.value = true
  try {
    const [state, detail] = await Promise.allSettled([
      getDeviceOpState(device.id),
      getLicenseDeviceDetail(device.id)
    ])
    if (sequence !== readSequence || deviceOpLicense.value?.id !== device.id) return
    if (detail.status === 'fulfilled') Object.assign(device, detail.value.data)
    if (state.status === 'fulfilled') deviceOpState.value = state.value.data || null
    if (!quiet && (detail.status === 'rejected' || state.status === 'rejected')) {
      ElMessage.error(t('pages.licenses.detail.licenseInfo.deviceOps.loadError'))
    }
  } finally {
    if (sequence === readSequence) deviceOpLoading.value = false
  }
}

watch([deviceOpVisible, () => deviceOpLicense.value?.id], ([visible], _, onCleanup) => {
  if (!visible) return
  let closed = false
  let timer: ReturnType<typeof setTimeout>
  const poll = async () => {
    if (!document.hidden) await refreshDeviceOpState(true)
    if (!closed) timer = setTimeout(poll, 30000)
  }
  timer = setTimeout(poll, 30000)
  onCleanup(() => {
    closed = true
    clearTimeout(timer)
  })
})

const openDeviceOpState = async (device: LicenseDevice) => {
  deviceOpState.value = null
  deviceOpLicense.value = device
  deviceOpVisible.value = true
  await refreshDeviceOpState()
}

const handleDeviceOp = async (device: LicenseDevice, action: DeviceOpAction) => {
  if (!device?.id || deviceOpLoadingMap[device.id]) return
  deviceOpLoadingMap[device.id] = action
  try {
    const response = await createDeviceOp(device.id, action)
    deviceOpLicense.value = device
    deviceOpState.value = response.data?.state || null
    deviceOpVisible.value = true
    ElMessage.success(t('pages.licenses.detail.licenseInfo.deviceOps.submitted'))
  } catch (error: any) {
    ElMessage.error(
      error?.backendMessage ||
        error?.message ||
        t('pages.licenses.detail.licenseInfo.deviceOps.triggerError')
    )
  } finally {
    deviceOpLoadingMap[device.id] = ''
  }
}

const extractFilename = (contentDisposition?: string) => {
  if (!contentDisposition) return ''
  const utfMatch = /filename\*=utf-8''([^;]+)/i.exec(contentDisposition)
  if (utfMatch?.[1]) {
    try {
      return decodeURIComponent(utfMatch[1])
    } catch (error) {
      console.warn('Failed to decode filename from header:', error)
    }
  }

  const asciiMatch = /filename="?([^"]+)"?/i.exec(contentDisposition)
  return asciiMatch?.[1] || ''
}

const handleDownloadLicense = async (device: LicenseDevice) => {
  if (!device?.id) {
    ElMessage.warning(t('pages.licenses.detail.licenseInfo.messages.missingLicense'))
    return
  }

  downloadingMap[device.id] = true
  try {
    const response = await downloadLicenseFile(device.id)
    const disposition =
      response.headers?.['content-disposition'] || response.headers?.['Content-Disposition']
    const filename =
      extractFilename(disposition) ||
      `${device.customer_name || 'license'}-${device.id}.zip`

    const blobUrl = window.URL.createObjectURL(response.data)
    const link = document.createElement('a')
    link.href = blobUrl
    link.download = filename
    document.body.appendChild(link)
    link.click()
    document.body.removeChild(link)
    window.URL.revokeObjectURL(blobUrl)

    ElMessage.success(t('pages.licenses.detail.licenseInfo.messages.downloadSuccess'))
  } catch (error: any) {
    console.error('下载许可证失败:', error)
    const backendMessage = error?.backendMessage || error?.message
    ElMessage.error(
      backendMessage || t('pages.licenses.detail.licenseInfo.messages.downloadError')
    )
  } finally {
    downloadingMap[device.id] = false
  }
}

const handleRevokeLicense = async (device: LicenseDevice) => {
  if (!device?.id) {
    ElMessage.error(t('pages.licenses.detail.messages.missingId'))
    return
  }

  if (device.status === 'revoked') {
    return
  }

  let reason = ''
  try {
    const { value } = (await ElMessageBox.prompt(
      t('pages.licenses.detail.messages.revokeConfirm'),
      t('pages.licenses.detail.messages.revokeTitle'),
      {
        confirmButtonText: t('pages.licenses.detail.messages.revokeConfirmButton'),
        cancelButtonText: t('pages.licenses.detail.messages.revokeCancelButton'),
        type: 'warning',
        inputType: 'textarea',
        inputPlaceholder: t('pages.licenses.detail.messages.revokeReasonPlaceholder'),
        inputValidator: (val: string) => {
          if (!val || !val.trim()) {
            return t('pages.licenses.detail.messages.revokeReasonRequired')
          }
          if (val.trim().length > 500) {
            return t('pages.licenses.detail.messages.revokeReasonMax')
          }
          return true
        },
        inputErrorMessage: t('pages.licenses.detail.messages.revokeReasonRequired')
      }
    )) as MessageBoxInputData
    reason = value.trim()
  } catch {
    return
  }

  revokingMap[device.id] = true
  try {
    await revokeLicense(device.id, reason)
    ElMessage.success(t('pages.licenses.detail.messages.revokeSuccess'))
    await fetchDevices()
    emit('licenseRevoked')
  } catch (error: any) {
    ElMessage.error(error?.message || t('pages.licenses.detail.messages.revokeError'))
  } finally {
    revokingMap[device.id] = false
  }
}

const handleDeleteLicense = async (device: LicenseDevice) => {
  if (!device?.id || device.status !== 'revoked') return

  try {
    await ElMessageBox.confirm(
      t('pages.licenses.detail.messages.deleteLicenseConfirm'),
      t('pages.licenses.detail.messages.deleteLicenseTitle'),
      {
        confirmButtonText: t('pages.licenses.detail.messages.deleteLicenseConfirmButton'),
        cancelButtonText: t('pages.licenses.detail.messages.revokeCancelButton'),
        confirmButtonClass: 'dialog-confirm-danger',
        type: 'warning'
      }
    )
  } catch {
    return
  }

  deletingMap[device.id] = true
  try {
    await deleteLicenseDevice(device.id)
    ElMessage.success(t('pages.licenses.detail.messages.deleteLicenseSuccess'))
    await fetchDevices()
    emit('licenseDeleted')
  } catch (error: any) {
    ElMessage.error(error?.backendMessage || error?.message || t('pages.licenses.detail.messages.deleteLicenseError'))
  } finally {
    deletingMap[device.id] = false
  }
}

const submitAddLicense = async () => {
  if (!addFormRef.value) return

  try {
    await addFormRef.value.validate()
    if (!authorizationCodeId.value) {
      throw new Error(t('pages.licenses.detail.licenseModal.messages.missingAuthorization'))
    }

    submitting.value = true
    const payload: LicenseDeviceCreateRequest = {
      authorization_code_id: authorizationCodeId.value,
      hardware_fingerprint: addForm.hardware_fingerprint.trim()
    }

    if (addForm.remark.trim()) {
      payload.device_info = { remark: addForm.remark.trim() }
    }

    const response = await createLicenseDevice(payload)
    if (response.code === '000000') {
      ElMessage.success(
        response.message || t('pages.licenses.detail.licenseModal.messages.success')
      )
      addLicenseVisible.value = false
      resetAddForm()
      await fetchDevices()
    } else {
      throw new Error(response.message || t('pages.licenses.detail.licenseModal.messages.error'))
    }
  } catch (error: any) {
    console.error('创建许可证失败:', error)
    ElMessage.error(error.message || t('pages.licenses.detail.licenseModal.messages.error'))
  } finally {
    submitting.value = false
  }
}
</script>

<style lang="scss" scoped>
.license-info-container {
  width: 100%;
}

.license-add-dialog {
  :deep(.el-dialog) {
    border-radius: 0;
    padding-bottom: 12px;
  }

  :deep(.el-dialog__header) {
    margin-right: 0;
    border-bottom: 1px solid #f0f2f5;
    padding: 16px 24px;
  }

  :deep(.el-dialog__title) {
    
    font-size: 18px;
    font-weight: 600;
    color: var(--app-text-primary);
  }

  :deep(.el-dialog__body) {
    padding: 16px 24px 0;
  }

  :deep(.el-dialog__footer) {
    padding: 0 24px 24px;
  }
}

.dialog-description {
  font-size: 14px;
  color: var(--app-text-secondary);
  line-height: 22px;
  margin-bottom: 16px;
}

.license-form-dialog {
  :deep(.el-form-item__label) {
    font-weight: 500;
    color: var(--app-text-primary);
  }
}

.auth-code-row {
  display: flex;
  align-items: center;
  gap: 12px;

  :deep(.el-input__wrapper) {
    background: rgba(247, 248, 250, 0.8);
  }
}

.copy-btn {
  padding: 0 8px;
}

.dialog-footer {
  display: flex;
  justify-content: flex-end;
  gap: 12px;
}

.action-bar {
  margin-bottom: 16px;

  :deep(.el-button) {
    padding: 7px 16px;
    
    font-size: 14px;
    font-weight: 500;
    line-height: 21px;
    border-radius: 0;
  }
}

.devices-list {
  display: flex;
  flex-direction: column;
  gap: 16px;
}

.device-card {
  background: var(--app-content-bg);
  border: 1px solid var(--app-border-color);
  border-radius: 0;
  padding: 16px 20px;
}

.device-header {
  margin-bottom: 20px;

  .device-title-row {
    display: flex;
    align-items: center;
    gap: 12px;
    margin-bottom: 12px;

    .device-title {
      
      font-size: 16px;
      font-weight: 700;
      line-height: 18px;
      color: var(--app-text-primary);
    }

    :deep(.el-tag) {
      padding: 7px 16px;
      height: 24px;
      
      font-size: 14px;
      font-weight: 500;
      line-height: 21px;
      border-radius: 0;

      &.el-tag--success {
        background: rgba(0, 194, 124, 0.08);
        border-color: transparent;
        color: #019C7C;
      }

      &.el-tag--danger {
        background: rgba(240, 20, 47, 0.08);
        border-color: transparent;
        color: #F0142F;
      }
    }
  }

  .device-info-row {
    display: flex;
    gap: 40px;

    .device-info-item {
      
      font-size: 14px;
      font-weight: 400;
      line-height: 22px;
      color: var(--app-text-primary);
    }
  }
}

.info-section {
  background: rgba(247, 248, 250, 0.7);
  border: 1px solid rgba(226, 226, 226, 0.6);
  border-radius: 0;
  padding: 16px;
  margin-bottom: 16px;

  &:last-child {
    margin-bottom: 0;
  }

  .section-header {
    display: flex;
    align-items: center;
    gap: 4px;
    margin-bottom: 16px;

    .section-title {
      
      font-size: 16px;
      font-weight: 700;
      line-height: 18px;
      color: var(--app-text-primary);
    }

    .section-subtitle {
      
      font-size: 14px;
      font-weight: 400;
      line-height: 18px;
      color: var(--app-text-secondary);
    }
  }
}

.hardware-section {
  .info-grid {
    display: flex;
    flex-direction: column;
    gap: 12px;

    .info-row {
      display: flex;
      align-items: center;
      gap: 30px;

      .info-label {
        
        font-size: 14px;
        font-weight: 400;
        line-height: 22px;
        color: var(--app-text-primary);
        white-space: nowrap;
        min-width: 100px;
      }

      .info-value {
        flex: 1;
        
        font-size: 14px;
        font-weight: 400;
        line-height: 22px;
        color: var(--app-text-primary);
        padding: 8px 12px;
        background: rgba(136, 165, 209, 0.2);
        border-radius: 0;
        word-break: break-all;
      }
    }
  }
}

.license-section {
  .license-content {
    display: flex;
    flex-direction: column;
    gap: 12px;

    .license-row {
      display: flex;
      align-items: center;
      gap: 30px;

      .license-label {
        
        font-size: 14px;
        font-weight: 400;
        line-height: 22px;
        color: var(--app-text-primary);
        white-space: nowrap;
        min-width: 100px;
      }

      .license-value {
        flex: 1;
        
        font-size: 14px;
        font-weight: 400;
        line-height: 22px;
        color: var(--app-text-primary);
        padding: 8px 12px;
        background: rgba(136, 165, 209, 0.2);
        border-radius: 0;
        word-break: break-all;

        &.status-text {
          color: #4763FF;
          background: transparent;
          padding: 0;
        }
      }
    }
  }

  .download-license-btn {
    min-width: 148px;
    background: #00C27C;
    border: none;
    color: var(--app-content-bg);
    
    font-size: 14px;
    font-weight: 500;
    line-height: 21px;
    border-radius: 0;

    &:hover {
      background: #019C7C;
    }
  }
}

.download-section {
  display: flex;
  justify-content: space-between;
  gap: 12px;
  flex-wrap: wrap;

  .action-group {
    display: flex;
    gap: 12px;
    flex-wrap: wrap;
  }

  .el-button + .el-button {
    margin-left: 0;
  }
}

.usage-section {
  .usage-stats {
    display: grid;
    grid-template-columns: repeat(4, minmax(0, 1fr));
    gap: 12px;
  }

  .usage-stat {
    padding: 10px 12px;
    background: var(--app-content-bg);
    border: 1px solid rgba(226, 226, 226, 0.8);
  }

  .usage-stat-label {
    font-size: 12px;
    line-height: 18px;
    color: var(--app-text-secondary);
  }

  .usage-stat-value {
    margin-top: 4px;
    font-size: 16px;
    font-weight: 600;
    line-height: 22px;
    color: var(--app-text-primary);
    font-variant-numeric: tabular-nums;
  }

  .usage-hardware {
    display: flex;
    gap: 12px;
    align-items: baseline;
    margin-top: 12px;
    font-size: 14px;
    line-height: 22px;
    color: var(--app-text-primary);
    word-break: break-all;
  }
}

@media (max-width: 768px) {
  .usage-section .usage-stats {
    grid-template-columns: repeat(2, minmax(0, 1fr));
  }
}

.revoke-license-btn {
  min-width: 148px;
  border: 1px solid #F0142F;
  color: #F0142F;
  background: transparent;

  &:hover:not(.is-disabled) {
    background: rgba(240, 20, 47, 0.08);
    color: #d01228;
    border-color: #d01228;
  }
}

.delete-license-btn {
  min-width: 148px;
}

.device-op-btn {
  min-width: 132px;
  border: 1px solid rgba(71, 99, 255, 0.35);
  color: #4763ff;
  background: transparent;
  border-radius: 0;

  &:hover:not(.is-disabled) {
    background: rgba(71, 99, 255, 0.08);
    border-color: #4763ff;
    color: #4763ff;
  }
}

.device-op-body {
  display: flex;
  flex-direction: column;
  gap: 16px;
}

.device-op-block {
  h4 {
    margin: 0 0 10px;
    font-size: 15px;
    font-weight: 600;
    color: var(--app-text-primary);
  }
}

.device-op-table {
  margin-top: 12px;
}

.device-op-details { margin-top: 12px; }
.device-op-details summary { cursor: pointer; }

.device-op-json {
  margin: 12px 0 0;
  padding: 12px;
  max-height: 240px;
  overflow: auto;
  font-size: 12px;
  line-height: 18px;
  color: var(--app-text-primary);
  background: rgba(136, 165, 209, 0.12);
  border-radius: 0;
}

.empty-state {
  display: flex;
  align-items: center;
  justify-content: center;
  min-height: 500px;
  padding: 40px;
}

// 响应式布局
@media (max-width: 768px) {
  .device-header {
    .device-info-row {
      flex-direction: column;
      gap: 8px;
    }
  }

  .hardware-section {
    .info-grid {
      .info-row {
        flex-direction: column;
        align-items: flex-start;
        gap: 8px;

        .info-label {
          min-width: auto;
        }

        .info-value {
          width: 100%;
        }
      }
    }
  }

  .license-section {
    .license-content {
      .license-row {
        flex-direction: column;
        align-items: flex-start;
        gap: 8px;

        .license-label {
          min-width: auto;
        }

        .license-value {
          width: 100%;
        }
      }
    }
  }
}
</style>
