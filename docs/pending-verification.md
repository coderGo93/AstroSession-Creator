# Pending verification

Built, but not yet checked in real conditions. Remove each line once it is confirmed.

- [ ] Real N.I.N.A. session: lights, flats and logs (only fake files were used).
- [ ] Header keyword where N.I.N.A. writes its name (`SWCREATE` is assumed); if it differs, the program asks.
- [ ] Windows: the program, `AstroSession.bat`, colors, panels and symbols (also in the classic console), free space and dragging folders into the console.
- [ ] Windows writing to an HFS+ drive through MacDrive.
- [ ] Finding a real ASIAIR drive (by its `Autorun` or `Plan` folder), by USB and over the network.
- [ ] Windows: remembered folders, N.I.N.A. logs found in `%LOCALAPPDATA%\NINA\Logs`.
- [ ] Linux: the program and `AstroSession.command`.
- [ ] `AstroSession.command` opened with a double click in Finder (only run from Terminal).
- [ ] Release workflow with Go 1.27: tests on the three systems, the macOS app and the new assets.
- [ ] Windows: disconnecting a drive halfway and completing the transfer (its test cannot run there).
- [ ] Windows: the tests pass, but the window has only been compiled. Opening it, WebView2, dragging a folder, icon, sharpness on high-density screens, and the SmartScreen warning.
- [ ] macOS: the window on an Intel Mac and on macOS 12; the permission for external drives, which may be asked again after each update.
- [ ] macOS: closing with the red button during a transfer (only the quit and close commands were tested).
- [ ] Opening Finder or Explorer with "Open folder".
