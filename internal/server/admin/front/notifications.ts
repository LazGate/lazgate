import { uiText } from '@shared/uiText';
import { problemSubject, problemTitle, type Problem } from './administration/problems';
export interface Notification {
 id:string; kind:string; phase:'opened'|'resolved'|'restored'|'available'; subject:string;
 problem_id?:string; node_id?:string; operation_id?:string; created_ms:number; read:boolean;
}
export function notificationTitle(n:Notification):string {
 if(n.phase==='restored')return uiText("Previous settings restored");
 if(n.phase==='opened')return problemTitle(n.kind);
 return uiText(({connection:"VPN server connection restored",vpn:"VPN service restored",availability:"Availability restored",background:"Background task recovered",rollback:"Previous settings restored"} as Record<string,string>)[n.kind]||"Problem resolved");
}
export const notificationSubject=(n:Notification)=>problemSubject(n as unknown as Problem);
export function notificationPath(n:Notification):string {
 if(n.kind==='release')return '/administration/updates';
 if(n.operation_id)return `/nodes/operations/${encodeURIComponent(n.operation_id)}`;
 if(n.node_id)return `/nodes/${encodeURIComponent(n.node_id)}`;
 return n.problem_id?`/administration?problem=${encodeURIComponent(n.problem_id)}`:'/administration';
}
