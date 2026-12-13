import { message } from '@shared/uiText';
import { uiLanguage, uiText } from '@shared/uiText';
import { formatRegion } from '@shared/region';
export interface Problem {
  id: string; kind: string; subject: string; node_id?: string; operation_id?: string;
  detail: string; state: 'active' | 'resolved' | 'closed'; first_ms: number; last_ms: number;
  count: number; closed_ms: number; closed_by: string; resolution: string;
}
export const problemTitle = (kind: string) => uiText(({
  cascade_geoip: "Could not update country IP networks for cascades",
  availability: "Web interface unavailable from country",
  background: "Background task failed", operation: "Operation failed", rollback: "Settings could not be restored",
  connection: "VPN server connection lost", vpn: "VPN service is not running", request: "Internal request error",
} as Record<string, string>)[kind] || kind);
export const problemState = (state: string) => uiText(({ active: message("Active", "problem"), resolved: "Resolved", closed: "Closed by administrator" } as Record<string, string>)[state] || state);
export const problemDetail = (p: Problem) => p.kind === 'availability' ? uiText(({ unavailable: message("Unavailable", "server"), partial: "Partially unavailable" } as Record<string,string>)[p.detail] || p.detail) : p.detail;
export const problemSubject = (p: Problem) => p.kind === 'availability' ? formatRegion(p.subject, uiLanguage.value) : p.kind === 'background' ? uiText(({
  availability_monitor: "Availability checks by country",
  telemetry_aggregation: "Traffic aggregation", telemetry_cleanup: "Statistics history cleanup",
  operation_cleanup: "Operation history cleanup", transport_cleanup: "Message queue cleanup", event_cleanup: "Event cleanup",
  auth_cleanup: "Session and token cleanup",
  problem_cleanup: "Problem and notification history cleanup", node_monitor: "Server health monitoring", queue_worker: "Queue processing",
  queue_schedule: "Queue scheduling", queue_completion: "Saving command results",
} as Record<string, string>)[p.subject] || p.subject) : p.subject;
export const problemAdvice = (kind: string, subject = '', detail = '') =>
  kind === 'background' && subject === 'availability_monitor' && detail.startsWith('Globalping HTTP 400')
    ? uiText('Globalping rejected the measurement request. Check the request parameters. The check will retry automatically.')
    : uiText(({
  cascade_geoip: "The update will be retried automatically. Check the VPN server's access to GitHub and available disk space. Previous rules remain in use until the update is applied successfully.",
  availability: "Open availability details in the HTTPS section of the Administration page.",
  background: "The task will retry automatically. Check the failure details, database availability and free disk space.",
  operation: "Open the operation, check why it failed and retry after correcting the settings.",
  rollback: "Check the VPN server and retry the rollback in the operation journal.",
  connection: "Check that the server is running, has a network connection and can reach this application.",
  vpn: "Check the VPN service logs and settings. Restart the service if needed.",
  request: "The request did not complete successfully. Check the technical details and retry after resolving the problem.",
} as Record<string, string>)[kind] || '');
export const problemResolution = (value: string) => uiText(({
  availability_disabled: "Monitoring for this country was disabled or the service address changed",
  availability_restored: "Availability restored",
  task_succeeded: "Task completed successfully", connection_restored: "Connection restored", vpn_active: "VPN service is active",
  rollback_succeeded: "Previous settings restored", monitoring_disabled: "Monitoring stopped: the server was disabled, deleted or replaced",
} as Record<string, string>)[value] || value);
