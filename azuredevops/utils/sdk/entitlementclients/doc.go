// Package entitlementclients holds the tests that pin the vendored Azure DevOps SDK fork's
// entitlement-related clients and models (memberentitlementmanagement, licensing, licensingrule
// and commerce) to what the live service sends and accepts. The fork lives outside this module
// under third_party, so its behaviour is exercised from here against a recording test server.
package entitlementclients
