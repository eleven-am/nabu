import { graphql } from '@/lib/graphql/graphql'

export const CategoryFields = graphql(`
  fragment CategoryFields on Category {
    id
    name
    color
    builtinKey
  }
`)

export const CategoryRefFields = graphql(`
  fragment CategoryRefFields on CategoryRef {
    id
    name
    color
    builtinKey
  }
`)

export const CATEGORY_TOTALS = graphql(
  `
    query CategoryTotals($currency: String!, $from: Date!, $to: Date!) {
      categoryTotals(currency: $currency, from: $from, to: $to) {
        categories {
          currency
          total
          count
          category {
            ...CategoryFields
          }
        }
        coverage
      }
    }
  `,
  [CategoryFields],
)

export const CATEGORIES = graphql(
  `
    query Categories {
      categories(orderBy: [{ name: asc }, { id: asc }], take: 100) {
        ...CategoryFields
      }
    }
  `,
  [CategoryFields],
)

export const ASSIGN_CATEGORY = graphql(`
  mutation AssignCategory($scope: CategoryScopeInput!, $categoryId: UUID) {
    assignCategory(scope: $scope, categoryId: $categoryId)
  }
`)

export const ASSIGN_CATEGORY_TO_PAYEES = graphql(`
  mutation AssignCategoryToPayees($payeeKeys: [String!]!, $categoryId: UUID) {
    assignCategoryToPayees(payeeKeys: $payeeKeys, categoryId: $categoryId)
  }
`)

export const ASSIGN_CATEGORY_TO_SIMILAR_PAYEES = graphql(`
  mutation AssignCategoryToSimilarPayees($payeeKey: String!, $categoryId: UUID!) {
    assignCategoryToSimilarPayees(payeeKey: $payeeKey, categoryId: $categoryId)
  }
`)

export const RESET_CATEGORY = graphql(`
  mutation ResetCategory($scope: CategoryScopeInput!) {
    resetCategory(scope: $scope)
  }
`)

export const CREATE_CATEGORY = graphql(
  `
    mutation CreateCategory($name: String!, $color: CategoryColor!) {
      createCategory(name: $name, color: $color) {
        ...CategoryFields
      }
    }
  `,
  [CategoryFields],
)

export const UPDATE_CATEGORY = graphql(
  `
    mutation UpdateCategory($id: UUID!, $name: String, $color: CategoryColor) {
      updateCategory(id: $id, name: $name, color: $color) {
        ...CategoryFields
      }
    }
  `,
  [CategoryFields],
)

export const DELETE_CATEGORY = graphql(`
  mutation DeleteCategory($id: UUID!) {
    deleteCategory(id: $id)
  }
`)
