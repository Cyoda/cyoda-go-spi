# TDD Protocol

## Feature Development: RED → GREEN → REFACTOR

1. **RED:** Write the full test suite for the feature first. These tests are the executable contract. Run them to prove they fail.
2. **GREEN:** Implement the minimum code to make the tests pass. Do not write production code without a failing test driving it.
3. **REFACTOR:** Clean up the implementation while keeping all tests green.

Do not move to the next task until its tests and those of the packages it touches are green.

## Bug Fix TDD

1. **Reproduce:** Write a failing test that demonstrates the bug. Run it to confirm it fails.
2. **Fix:** Make the minimal code change to make the test pass.
3. **Verify:** Run the tests of the packages you touched. The full suite runs once, at the end of the change (below).

Never fix a bug without first writing a test that catches it. The test proves the bug exists and prevents regression.

## When to run which tests

A change gets one full run, at its end. Full runs in between inflate the
implementation time for very little gain.

- **While working:** the test you are driving, then the tests of the packages you
  touched. No full suite between steps, tasks or review rounds. A change of
  documents only needs no test run.
- **At the end, with a PR:** CI's run is the full run. Do not run tests just
  before you open or push a PR that CI is about to run anyway.
- **At the end, where no CI run follows:** the full suite locally, once.
- **After a CI failure:** the narrowest run that shows it, fix, push.
- **Collect small fixes into one push,** because each push costs a full CI run.
