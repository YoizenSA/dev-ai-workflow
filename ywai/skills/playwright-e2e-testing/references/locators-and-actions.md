## Locator Strategies

### Best Practice: Role-based Locators

```typescript
import { test, expect } from '@playwright/test';

test('accessible locators', async ({ page }) => {
  await page.goto('/form');

  // By role (BEST - accessible and stable)
  await page.getByRole('button', { name: 'Submit' }).click();
  await page.getByRole('textbox', { name: 'Email' }).fill('user@example.com');
  await page.getByRole('checkbox', { name: 'Subscribe' }).check();
  await page.getByRole('link', { name: 'Learn more' }).click();

  // By label (good for forms)
  await page.getByLabel('Password').fill('secret123');

  // By placeholder
  await page.getByPlaceholder('Search...').fill('query');

  // By text
  await page.getByText('Welcome back').click();
  await page.getByText(/hello/i).isVisible();

  // By test ID (good for dynamic content)
  await page.getByTestId('user-profile').click();

  // By title
  await page.getByTitle('Close dialog').click();

  // By alt text (images)
  await page.getByAltText('User avatar').click();
});
```

### CSS and XPath Locators

```typescript
test('CSS and XPath locators', async ({ page }) => {
  // CSS selectors
  await page.locator('button.primary').click();
  await page.locator('#user-menu').click();
  await page.locator('[data-testid="submit-btn"]').click();
  await page.locator('div.card:first-child').click();

  // XPath (use sparingly)
  await page.locator('xpath=//button[contains(text(), "Submit")]').click();

  // Chaining locators
  const form = page.locator('form#login-form');
  await form.locator('input[name="email"]').fill('user@example.com');
  await form.locator('button[type="submit"]').click();

  // Filter locators
  await page.getByRole('listitem')
    .filter({ hasText: 'Product 1' })
    .getByRole('button', { name: 'Add to cart' })
    .click();
});
```

## User Interactions

### Form Interactions

Act through locators, never `page.fill(selector)`/`page.type(selector)`: the
page-level selector methods are discouraged and `page.type` is deprecated.

```typescript
test('form interactions', async ({ page }) => {
  await page.goto('/form');

  // Text inputs: fill replaces the value in one step
  await page.getByLabel('Email').fill('user@example.com');
  // Only when the app reacts to each keystroke (autocomplete, masks)
  await page.getByLabel('Message').pressSequentially('Hello', { delay: 100 });

  // Checkboxes and radios
  await page.getByRole('checkbox', { name: 'Subscribe' }).check();
  await page.getByRole('radio', { name: 'Express shipping' }).check();

  // Selects
  await page.getByLabel('Country').selectOption('US');
  await page.getByLabel('Color').selectOption({ label: 'Blue' });
  await page.getByLabel('Sizes').selectOption(['small', 'large']); // multi-select

  // File uploads
  await page.getByLabel('Attachment').setInputFiles('path/to/file.pdf');
  await page.getByLabel('Attachment').setInputFiles([]); // clear
});
```

### Mouse and Keyboard

```typescript
test('mouse and keyboard interactions', async ({ page }) => {
  const save = page.getByRole('button', { name: 'Save' });
  await save.click();
  await save.dblclick();
  await save.click({ button: 'right' });
  await save.click({ modifiers: ['Shift'] });

  // Hover, then assert what it reveals
  await page.getByText('Details').hover();
  await expect(page.getByRole('tooltip')).toBeVisible();

  // Drag and drop
  await page.getByTestId('card-1').dragTo(page.getByTestId('done-column'));

  // Keyboard on a focused element
  await page.getByLabel('Search').press('Enter');
  await page.keyboard.press('Control+A');
});
```

### Waiting

Web-first assertions and locator actions already wait. Add an explicit wait
only for something no assertion covers. See
[condition-based-waiting.md](condition-based-waiting.md).

```typescript
test('waiting', async ({ page }) => {
  // Element state: assert it, do not waitForSelector it
  await expect(page.getByRole('dialog')).toBeVisible();
  await expect(page.getByTestId('spinner')).toBeHidden();

  // Navigation
  await page.waitForURL('**/dashboard');

  // A response the next step depends on: start waiting before the action
  const saved = page.waitForResponse(r => r.url().includes('/api/orders') && r.ok());
  await page.getByRole('button', { name: 'Place order' }).click();
  await saved;

  // A popup
  const popupPromise = page.waitForEvent('popup');
  await page.getByRole('link', { name: 'Open report' }).click();
  const popup = await popupPromise;

  // Never: waitForLoadState('networkidle') (discouraged: polling, analytics and
  // websockets keep the network busy) or waitForTimeout(n) (a guess).
});
```

## Assertions

### Common Assertions

```typescript
import { test, expect } from '@playwright/test';

test('assertions', async ({ page }) => {
  await page.goto('/dashboard');

  // Visibility
  await expect(page.locator('.header')).toBeVisible();
  await expect(page.locator('.loading')).toBeHidden();
  await expect(page.locator('.optional')).not.toBeVisible();

  // Text content
  await expect(page.locator('h1')).toHaveText('Dashboard');
  await expect(page.locator('h1')).toContainText('Dash');
  await expect(page.locator('.message')).toHaveText(/welcome/i);

  // Attributes
  await expect(page.locator('button')).toBeEnabled();
  await expect(page.locator('button')).toBeDisabled();
  await expect(page.locator('input')).toHaveAttribute('type', 'email');
  await expect(page.locator('input')).toHaveValue('test@example.com');

  // CSS
  await expect(page.locator('.button')).toHaveClass('btn-primary');
  await expect(page.locator('.button')).toHaveClass(/btn-/);
  await expect(page.locator('.element')).toHaveCSS('color', 'rgb(255, 0, 0)');

  // Count
  await expect(page.locator('.item')).toHaveCount(5);

  // URL and title
  await expect(page).toHaveURL('http://localhost:3000/dashboard');
  await expect(page).toHaveURL(/dashboard$/);
  await expect(page).toHaveTitle('Dashboard - My App');
  await expect(page).toHaveTitle(/Dashboard/);

  // Screenshot comparison
  await expect(page).toHaveScreenshot('dashboard.png');
  await expect(page.locator('.widget')).toHaveScreenshot('widget.png');
});
```

### Custom Assertions

```typescript
test('custom matchers', async ({ page }) => {
  // Soft assertions (continue test on failure)
  await expect.soft(page.locator('.title')).toHaveText('Welcome');
  await expect.soft(page.locator('.subtitle')).toBeVisible();

  // Multiple elements
  const items = page.locator('.item');
  await expect(items).toHaveCount(3);
  await expect(items.nth(0)).toContainText('First');
  await expect(items.nth(1)).toContainText('Second');

  // Poll assertions
  await expect(async () => {
    const response = await page.request.get('/api/status');
    expect(response.ok()).toBeTruthy();
  }).toPass({
    timeout: 10000,
    intervals: [1000, 2000, 5000],
  });
});
```
