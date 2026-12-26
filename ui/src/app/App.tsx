import { lazy, Suspense, useState } from 'react'
import { QueryClientProvider } from '@tanstack/react-query'
import { BrowserRouter, Routes, Route, Outlet, useLocation } from 'react-router-dom'
import './app.css'
import { groupOf } from '../features/statusbar/navigation'
import { StatusBar } from '../features/statusbar/StatusBar'
import { SubNav } from '../features/statusbar/SubNav'
import { OperatorTrustRail } from '../features/operator/OperatorTrustRail'
import { ChatPage } from '../pages/chat/ChatPage'
import { createAppQueryClient } from '../shared/api/queryClient'
import { t } from '../shared/i18n/strings'

const TerminalPage = lazy(() => import('../pages/terminal/TerminalPage').then(module => ({ default: module.TerminalPage })))
const DesktopPage = lazy(() => import('../pages/desktop/DesktopPage').then(module => ({ default: module.DesktopPage })))
const AgentTerminalsPage = lazy(() => import('../pages/agent-terminals/AgentTerminalsPage').then(module => ({ default: module.AgentTerminalsPage })))
const TracePage = lazy(() => import('../pages/trace/TracePage').then(module => ({ default: module.TracePage })))
const LogsPage = lazy(() => import('../pages/logs/LogsPage').then(module => ({ default: module.LogsPage })))
const GatewayPage = lazy(() => import('../pages/gateway/GatewayPage').then(module => ({ default: module.GatewayPage })))
const HealthPage = lazy(() => import('../pages/health/HealthPage').then(module => ({ default: module.HealthPage })))

function Layout() {
  const hasSubNav = (groupOf(useLocation().pathname)?.pages.length ?? 0) > 1
  return (
    <div className={hasSubNav ? 'app-shell has-subnav' : 'app-shell'}>
      <a className="skip-link" href="#main-content">{t('app.skipToContent')}</a>
      <StatusBar />
      <OperatorTrustRail />
      <SubNav />
      <Suspense fallback={<div className="route-loading" role="status" aria-live="polite">{t('app.routeLoading')}</div>}>
        <div id="main-content" className="route-content" tabIndex={-1}><Outlet /></div>
      </Suspense>
    </div>
  )
}

export function App(): JSX.Element {
  const [queryClient] = useState(createAppQueryClient)
  return (
    <QueryClientProvider client={queryClient}>
      <BrowserRouter>
        <Routes>
          <Route element={<Layout />}>
            <Route path="/" element={<ChatPage />} />
            <Route path="/terminal" element={<TerminalPage />} />
            <Route path="/desktop" element={<DesktopPage />} />
            <Route path="/trace" element={<TracePage />} />
            <Route path="/agent-terminals" element={<AgentTerminalsPage />} />
            <Route path="/logs" element={<LogsPage />} />
            <Route path="/gateway" element={<GatewayPage />} />
            <Route path="/health" element={<HealthPage />} />
          </Route>
        </Routes>
      </BrowserRouter>
    </QueryClientProvider>
  )
}
