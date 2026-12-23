// The Tabler outline icons the UI uses, under stable local names and with the
// DESIGN.md defaults (stroke 1.75, 16px as in buttons; the rail passes 18).
// Decorative by default: the label next to an icon carries the meaning.
import { createElement, type ComponentType } from "react";
import {
  IconAdjustmentsHorizontal as AdjustmentsHorizontal,
  IconAlertTriangle as AlertTriangle,
  IconBell as Bell,
  IconBuilding as Building,
  IconCheck as Check,
  IconChevronDown as ChevronDown,
  IconChevronRight as ChevronRight,
  IconDeviceTv as DeviceTv,
  IconDotsVertical as DotsVertical,
  IconFileReport as FileReport,
  IconKey as Key,
  IconLayoutDashboard as LayoutDashboard,
  IconLayoutSidebarLeftCollapse as LayoutSidebarLeftCollapse,
  IconListSearch as ListSearch,
  IconMap2 as Map2,
  IconPlus as Plus,
  IconRadar2 as Radar2,
  IconRefresh as Refresh,
  IconSearch as Search,
  IconSend as Send,
  IconServer2 as Server2,
  IconTopologyStar3 as TopologyStar3,
  IconUsers as Users,
  IconX as X,
  type IconProps,
} from "@tabler/icons-react";

export type { IconProps };

function icon(Glyph: ComponentType<IconProps>) {
  return (props: IconProps) => createElement(Glyph, { size: 16, stroke: 1.75, "aria-hidden": true, ...props });
}

export const IconAdjustmentsHorizontal = icon(AdjustmentsHorizontal);
export const IconAlertTriangle = icon(AlertTriangle);
export const IconBell = icon(Bell);
export const IconBuilding = icon(Building);
export const IconCheck = icon(Check);
export const IconChevronDown = icon(ChevronDown);
export const IconChevronRight = icon(ChevronRight);
export const IconDeviceTv = icon(DeviceTv);
export const IconDotsVertical = icon(DotsVertical);
export const IconFileReport = icon(FileReport);
export const IconKey = icon(Key);
export const IconLayoutDashboard = icon(LayoutDashboard);
export const IconLayoutSidebarLeftCollapse = icon(LayoutSidebarLeftCollapse);
export const IconListSearch = icon(ListSearch);
export const IconMap2 = icon(Map2);
export const IconPlus = icon(Plus);
export const IconRadar2 = icon(Radar2);
export const IconRefresh = icon(Refresh);
export const IconSearch = icon(Search);
export const IconSend = icon(Send);
export const IconServer2 = icon(Server2);
export const IconTopologyStar3 = icon(TopologyStar3);
export const IconUsers = icon(Users);
export const IconX = icon(X);
