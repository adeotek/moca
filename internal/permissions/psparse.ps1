$ErrorActionPreference='Stop'
# The analyser's parse wrapper: one request per line on stdin, one JSON line per
# answer on stdout, until stdin closes. The same body answers a single request when
# the caller closes stdin after writing one line, which is why a fresh child needs no
# second script.
#
# It only parses. [Parser]::ParseInput returns an AST; nothing here invokes or
# evaluates the text, and the text arrives base64 on stdin so it can never reach a
# command line.
while ($null -ne ($line = [Console]::In.ReadLine())) {
  # An empty line is an empty script (base64 of ""), not a close: EOF is $null.
  try {
    $src = [Text.Encoding]::UTF8.GetString([Convert]::FromBase64String($line.Trim()))
    $t = $null; $e = $null
    $ast = [System.Management.Automation.Language.Parser]::ParseInput($src, [ref]$t, [ref]$e)
    $w = @()
    $ast.FindAll({ param($n) $n -is [System.Management.Automation.Language.FileRedirectionAst] }, $true) | ForEach-Object {
      $lit = ($_.Location -is [System.Management.Automation.Language.StringConstantExpressionAst])
      $tgt = if ($lit) { [string]$_.Location.Value } else { [string]$_.Location.Extent.Text }
      $w += [ordered]@{ t = $tgt; a = [bool]$_.Append; lit = $lit }
    }
    $dyn = @($ast.FindAll({ param($n)
      $n -is [System.Management.Automation.Language.ScriptBlockExpressionAst] -or
      $n -is [System.Management.Automation.Language.SubExpressionAst] -or
      $n -is [System.Management.Automation.Language.ArrayExpressionAst] -or
      $n -is [System.Management.Automation.Language.VariableExpressionAst] -or
      $n -is [System.Management.Automation.Language.ExpandableStringExpressionAst] -or
      $n -is [System.Management.Automation.Language.InvokeMemberExpressionAst] }, $true))
    $exec = @($ast.FindAll({ param($n)
      $n -is [System.Management.Automation.Language.InvokeMemberExpressionAst] -or
      $n -is [System.Management.Automation.Language.TypeExpressionAst] -or
      $n -is [System.Management.Automation.Language.ScriptBlockExpressionAst] -or
      $n -is [System.Management.Automation.Language.SubExpressionAst] -or
      $n -is [System.Management.Automation.Language.ArrayExpressionAst] -or
      $n -is [System.Management.Automation.Language.FunctionDefinitionAst] -or
      $n -is [System.Management.Automation.Language.ForStatementAst] -or
      $n -is [System.Management.Automation.Language.ForEachStatementAst] -or
      $n -is [System.Management.Automation.Language.WhileStatementAst] -or
      $n -is [System.Management.Automation.Language.DoWhileStatementAst] -or
      $n -is [System.Management.Automation.Language.DoUntilStatementAst] -or
      $n -is [System.Management.Automation.Language.SwitchStatementAst] -or
      $n -is [System.Management.Automation.Language.TrapStatementAst] -or
      $n -is [System.Management.Automation.Language.TryStatementAst] -or
      $n -is [System.Management.Automation.Language.UsingStatementAst] -or
      $n -is [System.Management.Automation.Language.TypeDefinitionAst] -or
      $n -is [System.Management.Automation.Language.ConvertExpressionAst] -or
      $n -is [System.Management.Automation.Language.DynamicKeywordStatementAst] -or
      $n -is [System.Management.Automation.Language.DataStatementAst] }, $true))
    $asgn = @($ast.FindAll({ param($n)
      $n -is [System.Management.Automation.Language.AssignmentStatementAst] }, $true))
    $cmds = @($ast.FindAll({ param($n) $n -is [System.Management.Automation.Language.CommandAst] }, $true) | ForEach-Object {
      $els = $_.CommandElements
      $k = $true
      $a = @()
      for ($i = 1; $i -lt $els.Count; $i++) {
        $el = $els[$i]
        $ty = $el.GetType().Name
        if ($ty -eq 'CommandParameterAst') {
          if ($el.Argument) {
            $aty = $el.Argument.GetType().Name
            if ($aty -eq 'StringConstantExpressionAst') {
              $a += [ordered]@{ p = $el.ParameterName; v = $el.Argument.Value; q = ($el.Argument.StringConstantType -ne 'BareWord') }
            }
            elseif ($aty -eq 'ConstantExpressionAst') {
              $a += [ordered]@{ p = $el.ParameterName; v = [string]$el.Argument.Value; n = $true }
            }
            else {
              $k = $false
              $a += [ordered]@{ p = $el.ParameterName; d = $aty }
            }
          }
          else { $a += [ordered]@{ p = $el.ParameterName; v = $null } }
        }
        elseif ($ty -eq 'StringConstantExpressionAst') {
          $a += [ordered]@{ v = $el.Value; q = ($el.StringConstantType -ne 'BareWord') }
        }
        elseif ($ty -eq 'ConstantExpressionAst') {
          $a += [ordered]@{ v = [string]$el.Value; n = $true }
        }
        elseif ($ty -eq 'ArrayLiteralAst') {
          $ok = $true
          $items = @()
          foreach ($c in $el.Elements) {
            if ($c.GetType().Name -eq 'StringConstantExpressionAst') { $items += [ordered]@{ v = $c.Value; q = ($c.StringConstantType -ne 'BareWord') } }
            else { $ok = $false }
          }
          if ($ok) { $a += [ordered]@{ arr = $items } }
          else { $k = $false; $a += [ordered]@{ d = $ty } }
        }
        else { $k = $false; $a += [ordered]@{ d = $ty } }
      }
      $nm = $null
      if ($_.GetCommandName()) { $nm = [string]$_.GetCommandName() }
      elseif ($els.Count -gt 0) { $k = $false; $nm = [string]$els[0].Extent.Text }
      $op = ''
      if ($_.InvocationOperator -eq 'Ampersand') { $op = '&' }
      elseif ($_.InvocationOperator -eq 'Dot') { $op = '.' }
      [ordered]@{ n = $nm; k = $k; a = $a; op = $op }
    })
    $json = [ordered]@{ e = @($e | ForEach-Object { $_.Message }); dyn = ($dyn.Count -gt 0); x = ($exec.Count -gt 0); asgn = ($asgn.Count -gt 0); w = $w; c = $cmds } | ConvertTo-Json -Depth 8 -Compress
  } catch {
    $json = [ordered]@{ e = @($_.Exception.Message); dyn = $true; x = $true; asgn = $true; w = @(); c = @() } | ConvertTo-Json -Depth 4 -Compress
  }
  [Console]::Out.WriteLine($json)
  [Console]::Out.Flush()
}
