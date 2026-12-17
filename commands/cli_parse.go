package commands

// flagsEndAtFirstArg is every command's StopOnNthArg: flags end at the first argument,
// as they did under urfave/cli v2, and the rest is arguments even when it starts with a
// dash. `vault run` and `q` pass what follows on as it is, and vaultArgs reads the flags
// typed after a vault command's arguments itself. urfave/cli v3 would otherwise read
// flags anywhere on the line.
var flagsEndAtFirstArg = new(1)
