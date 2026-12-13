import { describe, expect, it } from 'vitest';

import { routePath } from './routes';

describe('routePath', () => {
  it.each([
    ['../../src/app/(app)/moh/page.tsx', 'moh'],
    ['../../src/app/(app)/moh/orders/[id]/page.tsx', 'moh/orders/:id'],
    ['../../src/app/(app)/warehouse/catalogue/types/page.tsx', 'warehouse/catalogue/types'],
    ['../../src/app/(app)/profile/page.tsx', 'profile'],
  ])('%s → %s', (file, path) => {
    expect(routePath(file)).toBe(path);
  });
});
