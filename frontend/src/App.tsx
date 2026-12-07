import type { createBrowserRouter } from 'react-router';
import { RouterProvider } from 'react-router/dom';
import { UploadQueueProvider } from '@/contexts/UploadQueueProvider';
import { EditorDraftProvider } from '@/contexts/EditorDraftProvider';

function App({ router }: { router: ReturnType<typeof createBrowserRouter> }) {
  return (
    <EditorDraftProvider>
      <UploadQueueProvider><RouterProvider router={router} /></UploadQueueProvider>
    </EditorDraftProvider>
  );
}

export default App;

