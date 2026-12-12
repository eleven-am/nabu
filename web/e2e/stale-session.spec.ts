import { expect, test } from '@playwright/test'

const rateLimitWindow = { timeout: 20_000 }

test.beforeEach(async ({ context, baseURL }) => {
  await context.addCookies([{ name: 'nabu_session', value: 'a-token-the-server-no-longer-accepts', url: baseURL }])
})

test('a session cookie the server rejects still shows the sign-in page', async ({ page }) => {
  await page.goto('/login')
  await expect(page.getByRole('heading', { name: 'Sign in' })).toBeVisible(rateLimitWindow)
  await expect(page.getByText('Something went wrong')).toHaveCount(0)
})

test('a protected route with a rejected cookie redirects to sign-in and keeps the destination', async ({ page }) => {
  await page.goto('/transactions')
  await expect(page).toHaveURL(/\/login\?redirect=%2Ftransactions/, rateLimitWindow)
  await expect(page.getByRole('heading', { name: 'Sign in' })).toBeVisible(rateLimitWindow)
  await expect(page.getByText('Something went wrong')).toHaveCount(0)
})
