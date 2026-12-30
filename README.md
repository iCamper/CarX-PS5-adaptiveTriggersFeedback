# DriftTriggers

**Adaptive triggers for CarX Drift Racing Online on PC, using a PS5 controller.**

Feel the throttle buzz as your tires spin, hammer when you hit the rev limiter, and thump on every gear change. The brake gets heavier with speed and pulses when your front wheels lock. It works with the first CarX Drift Racing Online, not Online 2.

![The DriftTriggers window, with live trigger views and strength sliders](docs/window.png)

> **This is a new release.** If something doesn't feel right, please open an issue and attach `DriftTriggers.log`.

## What you need

- Windows 10 or 11
- CarX Drift Racing Online on Steam
- A PS5 controller (DualSense or DualSense Edge), by USB cable or Bluetooth

## Getting started

1. [Download **DriftTriggers.exe**](https://github.com/iCamper/CarX-PS5-adaptiveTriggersFeedback/raw/main/DriftTriggers.exe) and put it in its own folder. There is nothing to install, and nothing goes in your game folder.
2. Connect your controller.
3. Open **DriftTriggers.exe**. Windows may warn you that it doesn't recognise the program, because it isn't signed. If you're happy to go ahead, choose **More info**, then **Run anyway**.
4. Press a **Try** button in the window and squeeze the triggers to check they work.
5. Start CarX, get on track and press the throttle. The window says **Effects on** and shows your speed, revs and gear.

Leave the window open while you play. Closing it turns the effects off.

## What you'll feel

| When you... | Trigger | Feeling |
| --- | --- | --- |
| Spin your tires | Right (R2) | Buzzes, stronger the more they spin |
| Hit the rev limiter | Right (R2) | Hammers |
| Change up or down a gear | Right (R2) | A quick thump |
| Leave the ground | Right (R2) | Goes loose |
| Brake | Left (L2) | Pushes back, harder the faster you go |
| Lock your front wheels | Left (L2) | Pulses |
| Crash or land | Both | Shake, stronger for bigger crashes |

Normal controller rumble still comes from the game.

## Settings

Everything is in the window, and changes apply straight away, even mid-drift.

- **Overall intensity** turns every effect up or down together. Start here.
- **Effects** sets each one separately. 0% is off, 100% is the recommended feel and 200% is the maximum.
- **Try** plays an effect without needing the game.
- **Sensitivity** sets how little wheelspin or how light a bump sets off an effect.
- **Reset to defaults** puts everything back.

## Playing online

There is nothing to set up. DriftTriggers works out which car is yours by matching it to how you press the triggers, so it may take a second or so of driving to lock on.

## Bluetooth

Pair the controller in Windows as usual: hold the **Create** and **PS** buttons until the light flashes, then add it in Windows Bluetooth settings. DriftTriggers detects it by itself.

Bluetooth has had less testing than USB. If it doesn't work for you, please open an issue and attach `DriftTriggers.log`.

## Fixing problems

**The Try buttons are greyed out.**
The controller isn't connected. Unplug it and plug it back in, using a cable that carries data and not only power.

**Try does nothing.**
Close other controller programs such as DSX or DS4Windows, then try again.

**Try works, but nothing happens in the game.**
In Steam, right-click CarX Drift Racing Online, choose **Properties**, then **Controller**, and switch Steam Input on or off. If that doesn't help, turn off vibration in the game's own settings.

**It stays on "CarX found".**
Get on track and hold the throttle for a second. R2 needs to be your throttle and L2 your brake.

**It says this version of CarX is not supported yet.**
A game update changed something DriftTriggers relies on. Please open an issue with your log.

**It says Windows refused access.**
CarX is probably running as administrator. Close DriftTriggers, right-click it and choose **Run as administrator**.

**My settings don't save.**
Move DriftTriggers to a normal folder, such as one in Documents.

`DriftTriggers.log` is in the same folder as the program.

## Is it safe?

- It only **reads** from CarX. It never changes the game, its files or your car, and gives no advantage.
- It never connects to the internet. The settings window is a local page that only your own computer can open.
- It isn't made or approved by CarX Technologies, so use it online at your own choice.
- **Close it before playing games with strict anti-cheat**, such as Valorant or anything on FACEIT. They can object to programs that read another game's memory, even though this one only looks at CarX.

## How it works

CarX doesn't share driving data with other programs. Its physics file, `NativeCarX.dll`, contains small functions that each fetch one value, such as engine revs or a wheel's speed. DriftTriggers looks at your copy of that file to learn where each value is kept, then reads those values from the running game. Because it checks the file every time, most game updates shouldn't break it.

Everything you feel is based on the game's real physics: engine revs, the rev limiter, your gear, each wheel's speed and whether it touches the ground.

## For developers

You need [Go](https://go.dev/dl/) 1.21 or newer. There are no other dependencies.

```
go test .
go build -trimpath -ldflags "-H windowsgui" -o DriftTriggers.exe .
```

On Mac or Linux, put `GOOS=windows GOARCH=amd64` before `go build`.

| File | What it does |
| --- | --- |
| `effects.go` | Decides what the triggers do. Start here to change the feel |
| `car.go` | Reads a car, finds yours, and spots wheelspin, crashes and jumps |
| `layout.go` | Learns where the values are from `NativeCarX.dll` |
| `main_windows.go` | Ties everything together |
| `win_windows.go` | Talks to Windows, the controller and the game |
| `triggers.go`, `report.go` | Build the trigger effects and controller messages |
| `config.go` | Settings and their defaults |
| `server.go`, `ui.html` | The settings window |

## Credits

- [Nielk1](https://gist.github.com/Nielk1/6d54cc2c00d2201ccb8c2720ad7538db), for documenting the trigger effects
- [pydualsense](https://github.com/flok/pydualsense), for the controller message layout

Playing Wreckfest too? See [WreckTriggers](https://github.com/iCamper/PS5wreckfestfeedback). Only run one of them at a time.

DriftTriggers is a fan project. It is not connected to CarX Technologies or Sony.

## License

[MIT](LICENSE). Free to use, change and share.
