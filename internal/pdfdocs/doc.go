// Package pdfdocs produces the PDF documents nabu offers for download: receipts,
// account statements, all-accounts statements and tabs.
//
// Each entry point loads the figures a caller may see from the store, lays them out as
// a document, renders it, and returns a File with a descriptive name. The layout
// choices, wording and money formatting of each document live here; rendering is
// delegated to the documents package.
package pdfdocs
