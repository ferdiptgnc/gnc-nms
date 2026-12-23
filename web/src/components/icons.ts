// The Tabler outline icons the UI uses, under stable local names and with the
// DESIGN.md defaults (stroke 1.75, 16px as in buttons; the rail passes 18).
// Decorative by default: the label next to an icon carries the meaning.
import { createElement, type ComponentType } from "react";
import {
  IconAccessPoint as AccessPoint,
  IconActivity as Activity,
  IconAdjustmentsHorizontal as AdjustmentsHorizontal,
  IconAlertTriangle as AlertTriangle,
  IconArrowLeft as ArrowLeft,
  IconArrowsMaximize as ArrowsMaximize,
  IconArrowsMove as ArrowsMove,
  IconBell as Bell,
  IconBuilding as Building,
  IconCheck as Check,
  IconChevronDown as ChevronDown,
  IconChevronRight as ChevronRight,
  IconCircleCheck as CircleCheck,
  IconDeviceDesktop as DeviceDesktop,
  IconDeviceTv as DeviceTv,
  IconDotsVertical as DotsVertical,
  IconDownload as Download,
  IconFileReport as FileReport,
  IconHistory as History,
  IconKey as Key,
  IconLanguage as Language,
  IconLayoutDashboard as LayoutDashboard,
  IconLayoutSidebarLeftCollapse as LayoutSidebarLeftCollapse,
  IconLayoutSidebarLeftExpand as LayoutSidebarLeftExpand,
  IconListSearch as ListSearch,
  IconLogout as Logout,
  IconMap2 as Map2,
  IconMenu2 as Menu2,
  IconMinus as Minus,
  IconNetwork as Network,
  IconPencil as Pencil,
  IconPlugConnected as PlugConnected,
  IconPlus as Plus,
  IconPrinter as Printer,
  IconRadar2 as Radar2,
  IconRefresh as Refresh,
  IconRouter as Router,
  IconSearch as Search,
  IconSend as Send,
  IconServer2 as Server2,
  IconShieldLock as ShieldLock,
  IconTopologyStar3 as TopologyStar3,
  IconTrash as Trash,
  IconUser as User,
  IconUsers as Users,
  IconWorld as World,
  IconX as X,
  type IconProps,
} from "@tabler/icons-react";

export type { IconProps };

function icon(Glyph: ComponentType<IconProps>) {
  return (props: IconProps) => createElement(Glyph, { size: 16, stroke: 1.75, "aria-hidden": true, ...props });
}

export const IconAccessPoint = icon(AccessPoint);
export const IconActivity = icon(Activity);
export const IconAdjustmentsHorizontal = icon(AdjustmentsHorizontal);
export const IconAlertTriangle = icon(AlertTriangle);
export const IconArrowLeft = icon(ArrowLeft);
export const IconArrowsMaximize = icon(ArrowsMaximize);
export const IconArrowsMove = icon(ArrowsMove);
export const IconBell = icon(Bell);
export const IconBuilding = icon(Building);
export const IconCheck = icon(Check);
export const IconChevronDown = icon(ChevronDown);
export const IconChevronRight = icon(ChevronRight);
export const IconCircleCheck = icon(CircleCheck);
export const IconDeviceDesktop = icon(DeviceDesktop);
export const IconDeviceTv = icon(DeviceTv);
export const IconDotsVertical = icon(DotsVertical);
export const IconDownload = icon(Download);
export const IconFileReport = icon(FileReport);
export const IconHistory = icon(History);
export const IconKey = icon(Key);
export const IconLanguage = icon(Language);
export const IconLayoutDashboard = icon(LayoutDashboard);
export const IconLayoutSidebarLeftCollapse = icon(LayoutSidebarLeftCollapse);
export const IconLayoutSidebarLeftExpand = icon(LayoutSidebarLeftExpand);
export const IconListSearch = icon(ListSearch);
export const IconLogout = icon(Logout);
export const IconMap2 = icon(Map2);
export const IconMenu2 = icon(Menu2);
export const IconMinus = icon(Minus);
export const IconNetwork = icon(Network);
export const IconPencil = icon(Pencil);
export const IconPlugConnected = icon(PlugConnected);
export const IconPlus = icon(Plus);
export const IconPrinter = icon(Printer);
export const IconRadar2 = icon(Radar2);
export const IconRefresh = icon(Refresh);
export const IconRouter = icon(Router);
export const IconSearch = icon(Search);
export const IconSend = icon(Send);
export const IconServer2 = icon(Server2);
export const IconShieldLock = icon(ShieldLock);
export const IconTopologyStar3 = icon(TopologyStar3);
export const IconTrash = icon(Trash);
export const IconUser = icon(User);
export const IconUsers = icon(Users);
export const IconWorld = icon(World);
export const IconX = icon(X);
