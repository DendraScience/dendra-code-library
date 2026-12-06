// Package protoconv converts a contract and a case table to and from the
// API's protobuf messages, and runs those cases on a loaded module. The
// runner returns a FunctionTestResult per case, with the actual value set
// when the function returned one. It reads types from the module's contract
// and switches on the profile.
//
// It is the only package in this module that imports protobuf. The core
// packages stay free of it so they can be built for the browser. Server
// code imports protoconv. The checker does not: it is given a prelude that
// has already been rendered.
package protoconv
