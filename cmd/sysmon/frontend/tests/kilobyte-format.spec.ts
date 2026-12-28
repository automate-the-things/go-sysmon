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

import { test, expect } from '@playwright/test';
import { formatKilobytes } from '../src/lib/format';

/**
 * The API's cache_size is in kilobytes, so a 512 KB cache must not render as
 * "512.0 B".
 */
test.describe('formatKilobytes', () => {
  test('a size in KB gets a kilobyte-based unit', () => {
    expect(formatKilobytes(512)).toBe('512.0 KB');
    expect(formatKilobytes(36864)).toBe('36.0 MB');
    expect(formatKilobytes(1024 * 1024)).toBe('1.0 GB');
  });

  test('zero and invalid sizes pass through', () => {
    expect(formatKilobytes(0)).toBe('0 B');
    expect(formatKilobytes(Number.NaN)).toBe('-');
  });
});
