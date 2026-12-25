// Copyright (c) 2026 Jeremy Hahn
// Copyright (c) 2026 Automate The Things, LLC
//
// This file is part of go-sysmon.
//
// go-sysmon is dual-licensed:
//
// 1. GNU Affero General Public License v3.0 (AGPL-3.0)
//    See LICENSE file or visit https://www.gnu.org/licenses/agpl-3.0.html
//
// 2. Commercial License
//    Contact licensing@automatethethings.com for commercial licensing options.

/**
 * Column describes one column of a DataTable.
 *
 * Providing sortValue makes the column sortable; omit it for display-only
 * columns such as rendered bars or action buttons.
 */
export interface Column<Row> {
  /** Stable identifier, also used as the sort key. */
  key: string;
  label: string;
  align?: "left" | "right";
  /** Comparable value for sorting. Omit to disable sorting on this column. */
  sortValue?: (row: Row) => string | number;
  /** Tooltip explaining what the column means. */
  title?: string;
}
