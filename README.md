# lumixcopy v0.1.1

A standalone Windows x64 command for copying Panasonic DC-G100D originals over trusted home Wi-Fi. Both RAW and JPEG originals are selected by default, including pairs. No video, conversion, thumbnail cache, indexing database or remote upload.

## Connect the camera

1. Close LUMIX Sync. Insert the card and turn the camera on.
2. Press MENU/SET → Setup (spanner) → Wi-Fi → Wi-Fi Function → New Connection → Remote Shooting & View.
3. Press DISP. → Via Network → MENU/SET → From List. Choose the same home network as the PC and enter credentials on the camera. A previously selected network may reconnect automatically.
4. While the camera waits for a smartphone, run the command below from the executable's folder. Approve only lumixcopy if asked.
5. Leave the camera on until the summary. The client closes HTTP connections and discards its session ID. End Wi-Fi on the camera if still active.

Home Wi-Fi was tested. Menu labels follow [Panasonic pp. 382–386 and 415–417](https://help.na.panasonic.com/wp-content/uploads/2025/04/DCG100D_OperatingInstructions_ENG.pdf#page=386). For a direct connection, manually join the SSID on the camera's smartphone screen from Windows instead. Direct mode has not been tested.

## PowerShell

~~~powershell
.\lumixcopy.exe --list
.\lumixcopy.exe --dry-run "D:\Photography\Lumix"
.\lumixcopy.exe "D:\Photography\Lumix"
.\lumixcopy.exe --raw-only "D:\Photography\Lumix"
.\lumixcopy.exe --jpeg-only "D:\Photography\Lumix"
.\lumixcopy.exe --camera 192.168.1.113 --verbose --list
.\lumixcopy.exe --version
.\lumixcopy.exe --help
~~~

Put options before the destination. Use the parent of DCIM on a local NTFS volume. Replace the example IP with the current private camera address. Discovery uses SSDP on UDP 1900. Manual mode expects /Lumix/Server0/ddd on TCP 60606. Camera control and original downloads use TCP 80 and 50001. The program does not change the firewall or Wi-Fi configuration. If the camera reports connection failure, reconnect and retry. Avoid simultaneous phone sessions. Camera traffic is unencrypted.

## How copying works

- The camera supplies virtual names. Title 103-0393 and matching ID 01030393 map to DCIM/103_PANA/P1030393.RW2 or .JPG. This agreed convention assumes standard numbering. The actual card folder and prefix have not been independently verified. Custom or ambiguous titles are flagged.
- A recursive scan matches case-insensitive filenames anywhere under the destination, treating JPEG and JPG as equivalent. One matching size skips without a photo request. Multiple matches, unknown existing-file identity and size differences cause conflicts. Identical names and sizes cannot detect every card reset. Use separate destinations for different cards or numbering resets if needed.
- A fresh Browse checks each missing resource before a sequential transfer. Downloads require a reported size or HTTP Content-Length. A new random .partial is streamed, flushed and checked. RW2 checks include Panasonic and model tags, sensor dimensions and the raw data offset. JPEG checks require a DO original, CAM_ORG, plausible dimensions and a full decode. Bytes after the end marker are preserved. No pixels or EXIF are rewritten. Capture times without an offset use local PC time.
- NTFS hard-link creation atomically publishes the complete file without replacement. Only the temporary link created by this run is removed. A crash can leave an ignored .partial. Run again to retry missing files. Ctrl+C cancels. Transfers have a two-minute timeout per attempt and at most one retry. A 403 triggers a fresh access request and playback setup before retrying the same listing or file. Approve lumixcopy again if prompted. If renewal fails, the run stops with code 3. Three consecutive transfer failures also stop the run. The summary identifies any remaining unattempted files.
- No photographs are deleted from either source or destination. Keep the card until you have independently checked your backup.

## Exit status

| Code | Meaning |
|---|---|
| 0 | Success, including no new files |
| 1 | General, enumeration or usage error |
| 2 | Discovery, model or connection error, or invalid flag syntax |
| 3 | Access request failed |
| 4 | Transfer failure or cancellation during transfer |
| 5 | Conflicts or unrecognised items requiring attention |

## Build and test

Go 1.25 or newer. Tested with Go 1.27.0 and PowerShell 7 on Windows amd64. Standard library only, so no go.sum is needed.

~~~powershell
$env:CGO_ENABLED = '0'
go test ./...
go vet ./...
go build -trimpath -o lumixcopy.exe .
~~~

Set LUMIX_TEST_RW2 to a local G100D sample to include the optional real-file validation test. No images are bundled. For an optional live integration test, set LUMIX_LIVE_IP, LUMIX_LIVE_NAMES (comma-separated full names such as P1030393.RW2) and LUMIX_LIVE_DIRECTORY (a fresh test folder) and run go test -run TestSelectedLive -count=1 -v . This downloads the selected originals and repeats the comparison. Leave those variables unset for offline tests.

## Hardware evidence and limits

The UK camera advertised modelName LUMIX and modelNumber DC-G100D. Discovery, authorised access, playback and a complete seven-item listing worked over home Wi-Fi. Each item had a DO .RAW resource with CAM_RAW and two JPEG previews (DT and DL). One original transferred during the same session, exactly 24,122,368 bytes. LibRaw independently decoded 5200 × 3904 visible sensor samples. A repeat dry run skipped this sample and proposed six copies. A subsequent mixed test copied a 24,187,392-byte RAW and a 7,603,200-byte CAM_ORG JPEG from different shots. The JPEG decoded at 5184 × 3888 with 153 bytes after the end marker. Repeating the comparison skipped both files and transferred zero bytes. Shot 103-0432 exposed only RAW and previews, and the original JPEG endpoint returned 404. Both formats from one exposure are supported when advertised together, tested with mocks only. No preview is substituted for a missing original. See TODO.md for outstanding hardware checks.

## References and licensing

- [kupic](https://github.com/KhalidFinny/kupic/tree/d9fa03d/internal/camera), MIT. Adapted SSDP, camera control, SOAP and DIDL code. Keep KUPIC-LICENSE.txt with distributions.
- [LumaLink](https://github.com/Angelnable/LumaLink/blob/e1ae499/docs/compatibility.md), Apache 2.0. Reference for G100D virtual resources, request headers and refreshing Browse before transfers.
- [LUMIX Remote](https://github.com/sapoepsilon/lumix-remote/tree/9859776) and [fnos-lumix-sync](https://github.com/ahjsrhj/fnos-lumix-sync/tree/57538e9), MIT. Reviewed model differences, session handling and incremental transfer practices. Only kupic code was adapted.
