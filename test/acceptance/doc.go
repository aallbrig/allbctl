// Package acceptance holds end-to-end tests that drive the compiled allbctl
// binary exactly as a user would: real process, real arguments, real exit
// codes. They are compiled only with the "acceptance" build tag and run via
// `task test:acceptance`, which builds bin/allbctl first.
package acceptance
