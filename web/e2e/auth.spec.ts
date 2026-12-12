import { expect, test, type Page } from '@playwright/test'
import { admin } from './credentials'

async function signIn(page: Page) {
  await page.goto('/login')
  await page.getByLabel('Username').fill(admin.username)
  await page.getByLabel('Password').fill(admin.password)
  await page.getByRole('button', { name: 'Sign in' }).click()
}

test('signing in selects the primary currency and signing out protects the routes', async ({ page }) => {
  await signIn(page)

  await expect(page).toHaveURL('/')
  const currencies = page.getByRole('radiogroup', { name: 'Currency' })
  await expect(currencies.getByRole('radio', { name: 'EUR' })).toBeChecked()
  const pounds = currencies.getByRole('radio', { name: 'GBP' })
  await pounds.click()
  await expect(pounds).toBeChecked()
  await expect(page).toHaveURL(/currency=GBP/)

  await page.getByRole('navigation', { name: 'Main' }).getByRole('link', { name: 'Settings' }).click()
  await page.getByRole('button', { name: 'Sign out' }).click()
  await expect(page).toHaveURL(/\/login/)

  await page.goto('/transactions')
  await expect(page).toHaveURL(/\/login\?redirect=%2Ftransactions/)
  await expect(page.getByRole('heading', { name: 'Sign in' })).toBeVisible()
})
