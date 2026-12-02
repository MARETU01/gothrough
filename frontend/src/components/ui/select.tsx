import type { ComponentProps } from 'react';
import { ChevronDown } from 'lucide-react';
import { cn } from '@/utils/cn';
import './select.css';

// Style the picker where supported and retain the native control everywhere.
export function Select({ className, onKeyDown, ...props }: Omit<ComponentProps<'select'>, 'multiple' | 'size'>) {
  return <span className="app-select" data-disabled={props.disabled || undefined}>
    <select {...props} className={cn('app-select-control', className)} onKeyDown={event => {
      onKeyDown?.(event);
      // Let the browser dismiss its picker before an enclosing menu handles Escape.
      if (event.key === 'Escape' && globalThis.CSS?.supports('selector(:open)') && event.currentTarget.matches(':open')) {
        event.stopPropagation();
      }
    }} />
    <ChevronDown className="app-select-arrow" aria-hidden="true" />
  </span>;
}
