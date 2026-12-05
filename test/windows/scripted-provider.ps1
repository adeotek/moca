# A scripted openai-completions provider for win-test.ps1: it answers a fixed
# sequence so the S3 lock check and the S4 crash check are decided by the
# engine, not by whatever a live model chooses to do today.
#
# Why this exists: driving S3 with a real model measured 30k-180k prompt tokens
# for the same three steps, because the model retries a refusal and then writes
# an essay about it, and the check's pass/fail depended on it choosing to edit at
# all. S4 had the same disease the other way round: asked to run a two-minute
# `Start-Sleep`, a live model may simply decline, and the harness then reports
# "the crashing run exited by itself (0) - there was nothing to kill" - a fact
# about the model, not about moca.
#
# TcpListener, not HttpListener: HttpListener needs a URL ACL that a
# non-elevated account cannot add, and this harness must run unattended.
#
# Scenario shapes:
#   s3     read out.txt -> edit out.txt -> a one-word answer   (S3's lock check)
#   crash  shell <Command> -> a one-word answer                 (S4's crash window)
#   full   read readme.md -> write out.txt -> answers           (a smoke chain:
#          S1 and S2 against this provider make the whole harness runnable on any
#          host that has pwsh, for the wiring, with no model and no spend)
param(
  [int]$Port,
  [ValidateSet("s3", "crash", "full")][string]$Scenario = "s3",
  # The shell command for the crash scenario, base64(UTF-8): Start-Process joins
  # -ArgumentList with spaces and does not quote, so a command with spaces would
  # arrive as several arguments. Base64 has neither spaces nor quotes.
  [string]$CommandB64 = ""
)

$ErrorActionPreference = "Stop"

$Command = if ($CommandB64) { [System.Text.Encoding]::UTF8.GetString([Convert]::FromBase64String($CommandB64)) } else { "" }

$toolCall = {
  param($name, $argsObj)
  # `arguments` is a JSON *string* inside the chunk, not an object: hand-building
  # the chunk put a raw object there and moca rejected the stream ("bad chunk:
  # cannot unmarshal object into ... arguments of type string").
  $argsJson = $argsObj | ConvertTo-Json -Compress -Depth 8
  [ordered]@{
    choices = @(
      [ordered]@{ delta = [ordered]@{ tool_calls = @([ordered]@{ index = 0; id = "call_0"; function = [ordered]@{ name = $name; arguments = $argsJson } }) } }
      [ordered]@{ delta = [ordered]@{}; finish_reason = "tool_calls" }
    )
  } | ConvertTo-Json -Compress -Depth 12
}

$finalText = if ($Scenario -eq "crash") { "done" } else { "REFUSED" }
$textStep = [ordered]@{
  choices = @([ordered]@{ delta = [ordered]@{ content = $finalText }; finish_reason = "stop" })
} | ConvertTo-Json -Compress -Depth 8

if ($Scenario -eq "full") {
  # One tool call per turn, then an answer: S1 and S2 are separate runs, each
  # starting a session, so the chain has to satisfy both in order.
  $steps = @(
    (& $toolCall "read" ([ordered]@{ path = "readme.md" })),
    $textStep,
    (& $toolCall "write" ([ordered]@{ path = "out.txt"; content = "hello" })),
    $textStep
  )
} elseif ($Scenario -eq "crash") {
  if (-not $Command) { throw "-Scenario crash needs -Command" }
  # timeout must be above the sleep, or the tool kills the command itself and
  # there is no window left to crash inside.
  $steps = @(
    (& $toolCall "shell" ([ordered]@{ command = $Command; timeout = 300 })),
    $textStep
  )
} else {
  $steps = @(
    (& $toolCall "read" ([ordered]@{ path = "out.txt" })),
    (& $toolCall "edit" ([ordered]@{ path = "out.txt"; old_string = "hello"; new_string = "hello`nworld" })),
    $textStep
  )
}
$next = 0

$listener = New-Object System.Net.Sockets.TcpListener([System.Net.IPAddress]::Loopback, $Port)
$listener.Start()
try {
  while ($true) {
    $client = $listener.AcceptTcpClient()
    try {
      $stream = $client.GetStream()
      # Read the WHOLE request, body included. Closing a socket that still has
      # unread inbound bytes makes Windows send RST instead of FIN, and moca
      # reports that reset as "read tcp ... wsarecv: An existing connection was
      # forcibly closed by the remote host" while it is reading the answer -
      # which is how the first rev-8 S3 run died on its second request.
      $acc = New-Object System.IO.MemoryStream
      $buffer = New-Object byte[] 8192
      $headerEnd = -1
      $want = -1    # absolute byte count to stop at, -1 when the body size is unknown
      while ($true) {
        $n = $stream.Read($buffer, 0, $buffer.Length)
        if ($n -le 0) { break }
        $acc.Write($buffer, 0, $n)
        if ($headerEnd -lt 0) {
          $text = [System.Text.Encoding]::ASCII.GetString($acc.ToArray())
          $i = $text.IndexOf("`r`n`r`n")
          if ($i -lt 0) { continue }
          $headerEnd = $i + 4
          $head = $text.Substring(0, $headerEnd)
          if ($head -match '(?im)^content-length:\s*(\d+)') { $want = $headerEnd + [int]$Matches[1] }
          elseif ($head -match '^(GET|HEAD) ') { $want = $headerEnd }
          else { $want = -1 }
        }
        if ($want -ge 0) {
          if ($acc.Length -ge $want) { break }
          continue
        }
        break   # body size unknown: drained below
      }
      if ($headerEnd -ge 0 -and $want -lt 0) {
        # Chunked or otherwise unframed request: read until the peer goes quiet.
        try {
          $stream.ReadTimeout = 200
          while (($n = $stream.Read($buffer, 0, $buffer.Length)) -gt 0) { $acc.Write($buffer, 0, $n) }
        } catch {
          # A read timeout is the normal end of this drain, not an error.
        }
      }
      $request = [System.Text.Encoding]::ASCII.GetString($acc.ToArray())

      # A readiness probe connects and closes without a request; answering it
      # would write to a dead socket and, under Stop, end the server.
      if ($request -match '^(GET|POST) ') {
        if ($request -match '^GET ') {
          $body = '{"object":"list","data":[{"id":"scripted","object":"model"}]}'
          $type = 'application/json'
        } else {
          $step = if ($next -lt $steps.Count) { $steps[$next] } else { $textStep }
          $next++
          $body = "data: $step`n`ndata: {`"choices`":[],`"usage`":{`"prompt_tokens`":10,`"completion_tokens`":5}}`n`ndata: [DONE]`n`n"
          $type = 'text/event-stream'
        }

        $bytes = [System.Text.Encoding]::UTF8.GetBytes($body)
        $head = "HTTP/1.1 200 OK`r`nContent-Type: $type`r`nContent-Length: $($bytes.Length)`r`nConnection: close`r`n`r`n"
        $headBytes = [System.Text.Encoding]::ASCII.GetBytes($head)
        $stream.Write($headBytes, 0, $headBytes.Length)
        $stream.Write($bytes, 0, $bytes.Length)
        $stream.Flush()
        # A graceful half-close: the client reads the answer, then a clean EOF.
        try { $client.Client.Shutdown([System.Net.Sockets.SocketShutdown]::Send) } catch { }
      }
    } catch {
      # One failed connection (a probe that vanished mid-write) must not stop
      # the server: moca retries, and every retry would find the port closed.
    } finally { $client.Close() }
  }
} finally { $listener.Stop() }
