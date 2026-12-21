## Common Patterns

### Multi-Page Scenarios

```typescript
test('popup handling', async ({ page, context }) => {
  // Listen for new page
  const popupPromise = context.waitForEvent('page');
  await page.getByRole('link', { name: 'Open in new window' }).click();
  const popup = await popupPromise;

  await popup.waitForLoadState();
  await expect(popup).toHaveTitle('New Window');
  await popup.close();
});
```

### Conditional Logic

```typescript
test('handle optional elements', async ({ page }) => {
  await page.goto('/');

  // An overlay that may appear at any time: let Playwright dismiss it
  // whenever it blocks an action, instead of a racy isVisible() check
  await page.addLocatorHandler(
    page.getByRole('button', { name: 'Accept cookies' }),
    async (accept) => { await accept.click(); },
  );
  // isVisible() does not wait: an if on it races the page. Use it only for
  // something already settled by a previous assertion.
});
```

### Data-Driven Tests

```typescript
const testCases = [
  { input: 'hello', expected: 'HELLO' },
  { input: 'World', expected: 'WORLD' },
  { input: '123', expected: '123' },
];

for (const { input, expected } of testCases) {
  test(`transforms "${input}" to "${expected}"`, async ({ page }) => {
    await page.goto('/transform');
    await page.getByLabel('Text').fill(input);
    await page.getByRole('button', { name: 'Transform' }).click();
    await expect(page.getByTestId('result')).toHaveText(expected);
  });
}
```
