/*
 * Package staysaway holds one guard and no code: a test binary of this
 * program, started the way `go test` starts every one of them, with the
 * account's own folders in its environment, does what the program does
 * for anybody (writes down where the brain is, makes its key, probes the
 * drives, writes its log) and leaves those folders exactly as they were.
 *
 * Why it exists is in package account.
 */
package staysaway
