<script setup>
import { computed, onMounted, reactive, ref } from 'vue'
import { api } from '../api'

const loading = ref(true)
const loadError = ref('')
const forbidden = ref(false)
const actionError = ref('')
const success = ref('')

const providers = ref([])
const models = ref([])
const operations = ref([])
const routes = reactive({ standard: '', complex: '', image: '' })

const providerErrors = reactive({})
const modelErrors = reactive({})

const providerForm = reactive({ id: '', name: '', base_url: '', api_key: '' })
const modelForm = reactive({
  id: '',
  provider_id: '',
  display_name: '',
  model_name: '',
  temperature: 0,
  max_tokens: 100000,
  cost_per_1k_tokens: 0,
  supports_images: false
})

const roleLabels = {
  standard: 'standard — обычные задачи',
  complex: 'complex — сложные задачи',
  image: 'image — рисунки MetaPost'
}

const operationLabels = {
  check_extended_answer: 'Проверка части 2 (и тестовый запуск шаблона)',
  explain_error: 'Объяснение ошибки',
  session_summary: 'Разбор сессии',
  plan_comment: 'Комментарий к плану',
  forecast_comment: 'Комментарий к прогнозу',
  suggest_short_answer: 'Предложение ответа при импорте',
  generate_theory: 'Генерация теории',
  generate_subtopics: 'Генерация подтем',
  generate_illustration: 'Генерация рисунка MetaPost'
}

const providerNames = computed(() => {
  const result = {}
  for (const provider of providers.value) {
    result[provider.id] = provider.name
  }
  return result
})

const activeProviders = computed(() => {
  const result = {}
  for (const provider of providers.value) {
    result[provider.id] = provider.status === 'active'
  }
  return result
})

const usableModels = computed(() =>
  models.value.filter(
    (model) => model.status === 'active' && activeProviders.value[model.provider_id]
  )
)

function activeModelByID(id) {
  if (!id) {
    return null
  }
  return (
    usableModels.value.find((model) => model.id === id) ||
    null
  )
}

const standardModel = computed(() => activeModelByID(routes.standard))
const complexModel = computed(() => activeModelByID(routes.complex) || standardModel.value)
const imageModel = computed(() => activeModelByID(routes.image) || standardModel.value)
const complexUsesDefault = computed(
  () => !activeModelByID(routes.complex) && Boolean(standardModel.value)
)
const imageUsesDefault = computed(
  () => !activeModelByID(routes.image) && Boolean(standardModel.value)
)

function providerName(id) {
  return providerNames.value[id] || '—'
}

function clearObject(target) {
  for (const key of Object.keys(target)) {
    delete target[key]
  }
}

function describeError(err) {
  if (Array.isArray(err.details) && err.details.length > 0) {
    const related = err.details
      .map((item) => item.filter || item.id || item.kind)
      .filter(Boolean)
      .join(', ')
    if (related) {
      return `${err.message}: ${related}`
    }
  }
  return err.message || 'Ошибка запроса'
}

function handleValidation(err, target) {
  clearObject(target)
  const fields = err.fields || {}
  const keys = Object.keys(fields)
  if (keys.length === 0) {
    actionError.value = describeError(err)
    return
  }
  for (const key of keys) {
    target[key] = fields[key]
  }
  actionError.value = ''
}

function resetProviderForm() {
  providerForm.id = ''
  providerForm.name = ''
  providerForm.base_url = ''
  providerForm.api_key = ''
  clearObject(providerErrors)
}

function resetModelForm() {
  modelForm.id = ''
  modelForm.provider_id = providers.value[0]?.id || ''
  modelForm.display_name = ''
  modelForm.model_name = ''
  modelForm.temperature = 0
  modelForm.max_tokens = 100000
  modelForm.cost_per_1k_tokens = 0
  modelForm.supports_images = false
  clearObject(modelErrors)
}

async function load() {
  loading.value = true
  loadError.value = ''
  forbidden.value = false
  try {
    const [providersData, modelsData, routesData, operationsData] = await Promise.all([
      api('/admin/ai/providers'),
      api('/admin/ai/models'),
      api('/admin/ai/model-routes'),
      api('/admin/ai/operation-routes')
    ])
    providers.value = providersData.items || []
    models.value = modelsData.items || []
    const loaded = {}
    for (const item of routesData.items || []) {
      loaded[item.role] = item.model_id || ''
    }
    routes.standard = loaded.standard || ''
    routes.complex = loaded.complex || ''
    routes.image = loaded.image || ''
    operations.value = operationsData.items || []
    if (!modelForm.id && !modelForm.provider_id) {
      modelForm.provider_id = providers.value[0]?.id || ''
    }
  } catch (err) {
    if (err.status === 403) {
      forbidden.value = true
    } else {
      loadError.value = describeError(err)
    }
  } finally {
    loading.value = false
  }
}

async function saveProvider() {
  actionError.value = ''
  success.value = ''
  clearObject(providerErrors)
  try {
    const payload = {
      name: providerForm.name,
      base_url: providerForm.base_url,
      api_key: providerForm.api_key
    }
    if (providerForm.id) {
      await api(`/admin/ai/providers/${providerForm.id}`, {
        method: 'PATCH',
        body: JSON.stringify(payload)
      })
      success.value = 'Провайдер сохранён'
    } else {
      await api('/admin/ai/providers', {
        method: 'POST',
        body: JSON.stringify(payload)
      })
      success.value = 'Провайдер создан'
    }
    resetProviderForm()
    await load()
  } catch (err) {
    handleValidation(err, providerErrors)
  }
}

function editProvider(item) {
  actionError.value = ''
  success.value = ''
  providerForm.id = item.id
  providerForm.name = item.name
  providerForm.base_url = item.base_url
  providerForm.api_key = ''
  clearObject(providerErrors)
}

async function toggleProvider(item) {
  actionError.value = ''
  success.value = ''
  const status = item.status === 'active' ? 'disabled' : 'active'
  try {
    await api(`/admin/ai/providers/${item.id}/status`, {
      method: 'POST',
      body: JSON.stringify({ status })
    })
    success.value = status === 'active' ? 'Провайдер включён' : 'Провайдер отключён'
    await load()
  } catch (err) {
    actionError.value = describeError(err)
  }
}

async function deleteProvider(item) {
  if (!window.confirm(`Удалить провайдера «${item.name}»?`)) {
    return
  }
  actionError.value = ''
  success.value = ''
  try {
    await api(`/admin/ai/providers/${item.id}`, { method: 'DELETE' })
    if (providerForm.id === item.id) {
      resetProviderForm()
    }
    success.value = 'Провайдер удалён'
    await load()
  } catch (err) {
    actionError.value = describeError(err)
  }
}

async function saveModel() {
  actionError.value = ''
  success.value = ''
  clearObject(modelErrors)
  try {
    const payload = {
      provider_id: modelForm.provider_id,
      display_name: modelForm.display_name,
      model_name: modelForm.model_name,
      temperature: Number(modelForm.temperature),
      max_tokens: Number(modelForm.max_tokens),
      cost_per_1k_tokens: Number(modelForm.cost_per_1k_tokens),
      supports_images: Boolean(modelForm.supports_images)
    }
    if (modelForm.id) {
      await api(`/admin/ai/models/${modelForm.id}`, {
        method: 'PATCH',
        body: JSON.stringify(payload)
      })
      success.value = 'Модель сохранена'
    } else {
      await api('/admin/ai/models', {
        method: 'POST',
        body: JSON.stringify(payload)
      })
      success.value = 'Модель создана'
    }
    resetModelForm()
    await load()
  } catch (err) {
    handleValidation(err, modelErrors)
  }
}

function editModel(item) {
  actionError.value = ''
  success.value = ''
  modelForm.id = item.id
  modelForm.provider_id = item.provider_id
  modelForm.display_name = item.display_name
  modelForm.model_name = item.model_name
  modelForm.temperature = item.temperature
  modelForm.max_tokens = item.max_tokens
  modelForm.cost_per_1k_tokens = item.cost_per_1k_tokens
  modelForm.supports_images = Boolean(item.supports_images)
  clearObject(modelErrors)
}

async function toggleModel(item) {
  actionError.value = ''
  success.value = ''
  const status = item.status === 'active' ? 'disabled' : 'active'
  try {
    await api(`/admin/ai/models/${item.id}/status`, {
      method: 'POST',
      body: JSON.stringify({ status })
    })
    success.value = status === 'active' ? 'Модель включена' : 'Модель отключена'
    await load()
  } catch (err) {
    actionError.value = describeError(err)
  }
}

async function deleteModel(item) {
  if (!window.confirm(`Удалить модель «${item.display_name}»?`)) {
    return
  }
  actionError.value = ''
  success.value = ''
  try {
    await api(`/admin/ai/models/${item.id}`, { method: 'DELETE' })
    if (modelForm.id === item.id) {
      resetModelForm()
    }
    success.value = 'Модель удалена'
    await load()
  } catch (err) {
    actionError.value = describeError(err)
  }
}

async function saveRoutes() {
  actionError.value = ''
  success.value = ''
  try {
    await api('/admin/ai/model-routes', {
      method: 'PUT',
      body: JSON.stringify({
        roles: [
          { role: 'standard', model_id: routes.standard || null },
          { role: 'complex', model_id: routes.complex || null },
          { role: 'image', model_id: routes.image || null }
        ]
      })
    })
    success.value = 'Роли маршрутов сохранены'
    await load()
  } catch (err) {
    actionError.value = describeError(err)
  }
}

async function saveOperationRoute(operation, role) {
  actionError.value = ''
  success.value = ''
  try {
    const saved = await api(`/admin/ai/operation-routes/${encodeURIComponent(operation)}`, {
      method: 'PUT',
      body: JSON.stringify({ role })
    })
    const item = operations.value.find((row) => row.operation === operation)
    if (item) {
      item.role = saved.role
    }
    success.value = `Роль операции «${operationLabels[operation] || operation}» сохранена`
  } catch (err) {
    actionError.value = describeError(err)
    await load()
  }
}

onMounted(load)
</script>

<template>
  <h2>Модели AI</h2>

  <p v-if="loading" aria-busy="true">Загрузка...</p>
  <p v-else-if="forbidden" class="admin-empty" role="alert">
    Недоступно: раздел «Модели AI» доступен только администратору.
  </p>
  <div v-else-if="loadError" role="alert">
    <p class="admin-error">{{ loadError }}</p>
    <button type="button" class="secondary" @click="load">Повторить</button>
  </div>

  <template v-else>
    <p v-if="success" class="admin-success" role="status">{{ success }}</p>
    <p v-if="actionError" class="admin-error" role="alert">{{ actionError }}</p>

    <p v-if="!standardModel" class="admin-hint admin-hint--warn" role="status">
      AI не настроен: для роли standard не выбрана активная модель. Запросы к провайдеру не
      отправляются, учебный цикл работает в ограниченном режиме. Создайте провайдера и модель и
      назначьте модель роли standard.
    </p>
    <p class="admin-hint">
      Роль standard используется по умолчанию: если роль complex или image не назначена или ведёт
      на отключённую модель, обращения идут через модель standard.
    </p>

    <p v-if="providers.length === 0 && models.length === 0" class="admin-empty">
      Каталог пуст. Создайте провайдера и модель, затем назначьте модель роли standard, чтобы
      включить AI-контур.
    </p>

    <section>
      <h3>Провайдеры</h3>
      <form class="admin-form" @submit.prevent="saveProvider">
        <label>
          Имя
          <input v-model="providerForm.name" required />
          <small v-if="providerErrors.name" class="admin-field-error">{{ providerErrors.name }}</small>
        </label>
        <label>
          Базовый URL
          <input v-model="providerForm.base_url" required placeholder="https://api.example.ru/v1" />
          <small v-if="providerErrors.base_url" class="admin-field-error">{{ providerErrors.base_url }}</small>
        </label>
        <label>
          Ключ доступа
          <input
            v-model="providerForm.api_key"
            type="password"
            autocomplete="new-password"
            :placeholder="providerForm.id ? 'Оставьте пустым, чтобы сохранить прежний ключ' : ''"
            :required="!providerForm.id"
          />
          <small v-if="providerErrors.api_key" class="admin-field-error">{{ providerErrors.api_key }}</small>
        </label>
        <div class="admin-actions">
          <button type="submit">{{ providerForm.id ? 'Сохранить провайдера' : 'Создать провайдера' }}</button>
          <button v-if="providerForm.id" type="button" class="secondary" @click="resetProviderForm">
            Отмена
          </button>
        </div>
      </form>

      <p v-if="providers.length === 0" class="admin-hint">Провайдеров пока нет.</p>
      <div v-else class="admin-table-scroll">
        <table>
          <thead>
            <tr><th>Имя</th><th>Базовый URL</th><th>Ключ</th><th>Статус</th><th></th></tr>
          </thead>
          <tbody>
            <tr v-for="item in providers" :key="item.id">
              <td>{{ item.name }}</td>
              <td>{{ item.base_url }}</td>
              <td>{{ item.has_api_key ? '•••••••• (ключ задан)' : 'Ключ не задан' }}</td>
              <td>{{ item.status === 'active' ? 'Активен' : 'Отключён' }}</td>
              <td class="admin-actions">
                <button type="button" class="secondary" @click="editProvider(item)">Изменить</button>
                <button type="button" class="secondary" @click="toggleProvider(item)">
                  {{ item.status === 'active' ? 'Отключить' : 'Включить' }}
                </button>
                <button type="button" class="secondary" @click="deleteProvider(item)">Удалить</button>
              </td>
            </tr>
          </tbody>
        </table>
      </div>
    </section>

    <section>
      <h3>Модели</h3>
      <form class="admin-form admin-form--ai-model" @submit.prevent="saveModel">
        <label>
          Провайдер
          <select v-model="modelForm.provider_id" required>
            <option value="" disabled>Выберите провайдера</option>
            <option v-for="provider in providers" :key="provider.id" :value="provider.id">
              {{ provider.name }} ({{ provider.status === 'active' ? 'активен' : 'отключён' }})
            </option>
          </select>
          <small v-if="modelErrors.provider_id" class="admin-field-error">{{ modelErrors.provider_id }}</small>
        </label>
        <label class="ai-model-field--wide">
          Отображаемое имя
          <input v-model="modelForm.display_name" required />
          <small v-if="modelErrors.display_name" class="admin-field-error">{{ modelErrors.display_name }}</small>
        </label>
        <label>
          Имя модели
          <input v-model="modelForm.model_name" required />
          <small v-if="modelErrors.model_name" class="admin-field-error">{{ modelErrors.model_name }}</small>
        </label>
        <label>
          Температура
          <input v-model.number="modelForm.temperature" type="number" min="0" max="2" step="0.1" required />
          <small v-if="modelErrors.temperature" class="admin-field-error">{{ modelErrors.temperature }}</small>
        </label>
        <label>
          Лимит токенов
          <input v-model.number="modelForm.max_tokens" type="number" min="1" max="100000" step="1" required />
          <small v-if="modelErrors.max_tokens" class="admin-field-error">{{ modelErrors.max_tokens }}</small>
        </label>
        <label>
          Стоимость за 1K
          <input v-model.number="modelForm.cost_per_1k_tokens" type="number" min="0" step="0.000001" required />
          <small v-if="modelErrors.cost_per_1k_tokens" class="admin-field-error">
            {{ modelErrors.cost_per_1k_tokens }}
          </small>
        </label>
        <label class="ai-model-field--wide">
          <input v-model="modelForm.supports_images" type="checkbox" />
          Поддерживает изображения
          <small class="admin-hint">
            Модель принимает PNG, JPEG, GIF и WebP; без этого признака генерация решения с
            рисунками завершается ошибкой.
          </small>
        </label>
        <div class="admin-actions">
          <button type="submit">{{ modelForm.id ? 'Сохранить модель' : 'Создать модель' }}</button>
          <button v-if="modelForm.id" type="button" class="secondary" @click="resetModelForm">Отмена</button>
        </div>
      </form>

      <p v-if="models.length === 0" class="admin-hint">Моделей пока нет.</p>
      <div v-else class="admin-table-scroll">
        <table>
          <thead>
            <tr>
              <th>Название</th>
              <th>Модель</th>
              <th>Провайдер</th>
              <th>Температура</th>
              <th>Токены</th>
              <th>За 1K токенов</th>
              <th>Изображения</th>
              <th>Статус</th>
              <th></th>
            </tr>
          </thead>
          <tbody>
            <tr v-for="item in models" :key="item.id">
              <td>{{ item.display_name }}</td>
              <td>{{ item.model_name }}</td>
              <td>{{ providerName(item.provider_id) }}</td>
              <td>{{ item.temperature }}</td>
              <td>{{ item.max_tokens }}</td>
              <td>{{ item.cost_per_1k_tokens }}</td>
              <td>{{ item.supports_images ? 'Да' : 'Нет' }}</td>
              <td>{{ item.status === 'active' ? 'Активна' : 'Отключена' }}</td>
              <td class="admin-actions">
                <button type="button" class="secondary" @click="editModel(item)">Изменить</button>
                <button type="button" class="secondary" @click="toggleModel(item)">
                  {{ item.status === 'active' ? 'Отключить' : 'Включить' }}
                </button>
                <button type="button" class="secondary" @click="deleteModel(item)">Удалить</button>
              </td>
            </tr>
          </tbody>
        </table>
      </div>
    </section>

    <section>
      <h3>Роли маршрутов</h3>
      <form class="admin-form" @submit.prevent="saveRoutes">
        <label>
          {{ roleLabels.standard }}
          <select v-model="routes.standard">
            <option value="">Не назначена</option>
            <option v-for="model in usableModels" :key="model.id" :value="model.id">
              {{ model.display_name }} ({{ model.model_name }})
            </option>
          </select>
          <small v-if="!standardModel" class="admin-hint admin-hint--warn">
            Без активной модели standard AI считается ненастроенным.
          </small>
        </label>
        <label>
          {{ roleLabels.complex }}
          <select v-model="routes.complex">
            <option value="">Использовать standard</option>
            <option v-for="model in usableModels" :key="model.id" :value="model.id">
              {{ model.display_name }} ({{ model.model_name }})
            </option>
          </select>
          <small v-if="complexUsesDefault" class="admin-hint">
            Роль не назначена — используется модель standard: {{ standardModel.display_name }}
          </small>
          <small v-else-if="complexModel" class="admin-hint">
            Фактическая модель: {{ complexModel.display_name }}
          </small>
        </label>
        <label>
          {{ roleLabels.image }}
          <select v-model="routes.image">
            <option value="">Использовать standard</option>
            <option v-for="model in usableModels" :key="model.id" :value="model.id">
              {{ model.display_name }} ({{ model.model_name }})
            </option>
          </select>
          <small v-if="imageUsesDefault" class="admin-hint">
            Роль не назначена — используется модель standard: {{ standardModel.display_name }}
          </small>
          <small v-else-if="imageModel" class="admin-hint">
            Фактическая модель: {{ imageModel.display_name }}
          </small>
        </label>
        <div class="admin-actions">
          <button type="submit">Сохранить роли</button>
        </div>
      </form>
    </section>

    <section>
      <h3>Операции</h3>
      <p class="admin-hint">
        Список операций фиксирован. Выберите роль, через модель которой выполняется операция;
        изменения действуют без перезапуска сервера.
      </p>
      <div class="admin-table-scroll">
        <table>
          <thead><tr><th>Операция</th><th>Роль</th></tr></thead>
          <tbody>
            <tr v-for="item in operations" :key="item.operation">
              <td>
                {{ operationLabels[item.operation] || item.operation }}
                <small class="admin-hint"><code>{{ item.operation }}</code></small>
              </td>
              <td>
                <select
                  :value="item.role"
                  :aria-label="'Роль операции ' + item.operation"
                  @change="saveOperationRoute(item.operation, $event.target.value)"
                >
                  <option value="standard">standard</option>
                  <option value="complex">complex</option>
                  <option value="image">image</option>
                </select>
              </td>
            </tr>
          </tbody>
        </table>
      </div>
    </section>
  </template>
</template>
