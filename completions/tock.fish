# tock fish completions — add to ~/.config/fish/completions/tock.fish
complete -c tock -f
complete -c tock -n '__fish_use_subcommand' -a 'today hours projects plan export groups doctor' -d 'tock command'
complete -c tock -n '__fish_use_subcommand' -a '7d 30d "this month" "last month"' -d 'range'
complete -c tock -l range -s r -d 'date range' -a '7d 30d 90d today "this week" "this month"'
complete -c tock -l group -s g -d 'saved group'
complete -c tock -l project -s p -d 'projects'
complete -c tock -l ai -d 'ai time only'
complete -c tock -l human -d 'human time only'
complete -c tock -l json -d 'json output'
