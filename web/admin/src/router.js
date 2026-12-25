import { createRouter, createWebHistory } from 'vue-router'
import ExamsView from './views/ExamsView.vue'
import ExamYearsView from './views/ExamYearsView.vue'
import KimNumbersView from './views/KimNumbersView.vue'
import TopicsView from './views/TopicsView.vue'
import KesCodifierView from './views/KesCodifierView.vue'
import FopView from './views/FopView.vue'
import KimFopLinksView from './views/KimFopLinksView.vue'
import TheoryView from './views/TheoryView.vue'
import TasksView from './views/TasksView.vue'
import ImportView from './views/ImportView.vue'
import AIRequestsView from './views/AIRequestsView.vue'
import AiModelsView from './views/AiModelsView.vue'
import VariantsView from './views/VariantsView.vue'
import RubricsView from './views/RubricsView.vue'
import ScoreScalesView from './views/ScoreScalesView.vue'
import PromptsView from './views/PromptsView.vue'
import ReviewsView from './views/ReviewsView.vue'
import SessionInspectView from './views/SessionInspectView.vue'
import UsersView from './views/UsersView.vue'
import AuditView from './views/AuditView.vue'
import MaintenanceView from './views/MaintenanceView.vue'
import PlansView from './views/PlansView.vue'
import SubscriptionsView from './views/SubscriptionsView.vue'
import PaymentsView from './views/PaymentsView.vue'
import MetricsView from './views/MetricsView.vue'
import ToolsView from './views/ToolsView.vue'

const routes = [
  { path: '/', redirect: '/exams' },
  { path: '/exams', component: ExamsView },
  { path: '/exam-years', component: ExamYearsView },
  { path: '/kim-numbers', component: KimNumbersView },
  { path: '/topics', component: TopicsView },
  { path: '/kes-codifier', component: KesCodifierView },
  { path: '/fop', component: FopView },
  { path: '/kim-fop-links', component: KimFopLinksView },
  { path: '/theory', component: TheoryView },
  { path: '/tasks', component: TasksView },
  { path: '/import', component: ImportView },
  { path: '/ai-requests', component: AIRequestsView },
  { path: '/ai-models', component: AiModelsView },
  { path: '/variants', component: VariantsView },
  { path: '/rubrics', component: RubricsView },
  { path: '/score-scales', component: ScoreScalesView },
  { path: '/prompts', component: PromptsView },
  { path: '/reviews', component: ReviewsView },
  { path: '/sessions/:id', component: SessionInspectView },
  { path: '/users', component: UsersView },
  { path: '/audit', component: AuditView },
  { path: '/maintenance', component: MaintenanceView },
  { path: '/plans', component: PlansView },
  { path: '/subscriptions', component: SubscriptionsView },
  { path: '/payments', component: PaymentsView },
  { path: '/metrics', component: MetricsView },
  { path: '/tools', redirect: '/tools/drawings' },
  { path: '/tools/drawings', component: ToolsView, meta: { tab: 'drawings' } }
]

export default createRouter({
  history: createWebHistory('/admin'),
  routes
})
